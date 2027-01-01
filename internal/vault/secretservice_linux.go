package vault

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/retyc/retyc-desktop/internal/xdg"
)

// DefaultSealer returns the Sealer of the platform: on Linux, AES-256-GCM with a
// random key kept by the Secret Service of the session (GNOME Keyring, oo7,
// KWallet). Without one nothing is stored: there is no fallback.
func DefaultSealer() (Sealer, error) {
	return newAESSealer(newSecretService(xdg.AppID)), nil
}

// The names of the Secret Service (org.freedesktop.secrets, draft 0.2).
const (
	secrets        = "org.freedesktop.secrets"
	secretsPath    = dbus.ObjectPath("/org/freedesktop/secrets")
	ifaceService   = "org.freedesktop.Secret.Service"
	ifaceCollect   = "org.freedesktop.Secret.Collection"
	ifaceItem      = "org.freedesktop.Secret.Item"
	ifacePrompt    = "org.freedesktop.Secret.Prompt"
	ifaceSession   = "org.freedesktop.Secret.Session"
	defaultAlias   = "default"
	noObject       = dbus.ObjectPath("/")
	errServiceGone = "org.freedesktop.DBus.Error.ServiceUnknown"
)

const (
	// secretTimeout bounds one call to the Secret Service. A question to the
	// user is a prompt, which has answerTime.
	secretTimeout = 25 * time.Second
	// answerTime is how long a prompt waits for the user: the vault waits with
	// it, and the window of the service may be out of sight, or never come.
	answerTime = 5 * time.Minute
	// serviceTime is how long the service has to take its name, serviceTimeAtStart
	// while the session opens.
	serviceTime        = 2 * time.Second
	serviceTimeAtStart = time.Minute
)

// secretService keeps the key as an item of the Secret Service. The item is made
// in the default collection, which the login of the user opens on most desktops;
// it is looked for in all of them.
//
// Any program of the session may ask for it: the service does not tell the
// applications apart (spec § 8.3, the same limit as DPAPI).
type secretService struct {
	bus func() (*dbus.Conn, error)
	// name names the item.
	name string
	// answer bounds the wait for the user.
	answer time.Duration
	// opening is when the session is no longer taken for one that opens.
	opening time.Time
}

func newSecretService(name string) *secretService {
	return &secretService{bus: func() (*dbus.Conn, error) { return xdg.Bus() }, name: name, answer: answerTime}
}

// load implements keyStore.
func (s *secretService) load() (key []byte, err error) {
	err = s.with(func(c *secretClient) error {
		key, err = c.load(s.attributes())

		return err
	})

	return key, err
}

// create implements keyStore.
func (s *secretService) create() (key []byte, err error) {
	err = s.with(func(c *secretClient) error {
		key, err = c.create(s.attributes())

		return err
	})

	return key, err
}

// remove implements keyStore.
func (s *secretService) remove() error {
	return s.with(func(c *secretClient) error { return c.remove(s.attributes()) })
}

// mayAsk is true: reaching the key may ask the user to unlock the keyring.
func (s *secretService) mayAsk() bool { return true }

// mayReturn is true: the session may have another service than the last one, or
// another keyring.
func (s *secretService) mayReturn() bool { return true }

// atSessionStart gives the service more time to come. The bus may not know how
// to start it, when the session does.
func (s *secretService) atSessionStart() { s.opening = time.Now().Add(serviceTimeAtStart) }

// ready reports whether the session has a Secret Service.
func (s *secretService) ready() error {
	return s.with(func(*secretClient) error { return nil })
}

// attributes identify the item. They are not secret.
func (s *secretService) attributes() map[string]string {
	return map[string]string{"xdg:schema": s.name + ".vault", "application": s.name, "account": "vault"}
}

// with runs fn on a connection of its own: closing it closes the session and any
// prompt left open.
func (s *secretService) with(fn func(*secretClient) error) error {
	conn, err := s.bus()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoKeyring, err)
	}
	defer func() { _ = conn.Close() }()
	c := &secretClient{conn: conn, answer: s.answer}
	if err := c.start(max(serviceTime, time.Until(s.opening))); err != nil {
		return err
	}

	return fn(c)
}

// secretClient talks to the Secret Service over one connection.
type secretClient struct {
	conn   *dbus.Conn
	answer time.Duration // see secretService
}

// kwallets are the services of KDE that take the name of the Secret Service once
// they run: the bus may not know how to start that name there.
var kwallets = []string{"org.kde.secretservicecompat", "org.kde.kwalletd6", "org.kde.kwalletd5"}

// start makes sure that the service runs, starting it if the bus can, or waiting
// for it.
func (c *secretClient) start(wait time.Duration) error {
	err := c.startName(secrets)
	if !isBusError(err, errServiceGone) {
		return err
	}
	for _, name := range kwallets {
		if c.startName(name) == nil {
			break
		}
	}
	// It may take the name after its own, or be started by the session rather
	// than by the bus (oo7), a moment after the agent.
	if c.waitOwned(secrets, wait) {
		return nil
	}

	return fmt.Errorf("%w: %w", ErrNoKeyring, err)
}

func (c *secretClient) startName(name string) error {
	if c.owned(name) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), secretTimeout)
	defer cancel()

	return keyringError(c.conn.BusObject().
		CallWithContext(ctx, "org.freedesktop.DBus.StartServiceByName", 0, name, uint32(0)).Err)
}

func (c *secretClient) owned(name string) (owned bool) {
	return c.conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, name).Store(&owned) == nil && owned
}

// waitOwned waits for name, which a service that has just started may take after
// its own.
func (c *secretClient) waitOwned(name string, wait time.Duration) bool {
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if c.owned(name) {
			return true
		}
	}

	return false
}

// call calls method on an object of the service, and stores its answer in dst.
func (c *secretClient) call(path dbus.ObjectPath, method string, args []any, dst ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), secretTimeout)
	defer cancel()

	return keyringError(c.conn.Object(secrets, path).CallWithContext(ctx, method, 0, args...).Store(dst...))
}

// property reads a property of an object of the service.
func (c *secretClient) property(path dbus.ObjectPath, iface, name string) (any, error) {
	var v dbus.Variant
	err := c.call(path, "org.freedesktop.DBus.Properties.Get", []any{iface, name}, &v)

	return v.Value(), err
}

// load returns the key of the item of these attributes.
func (c *secretClient) load(attrs map[string]string) ([]byte, error) {
	items, err := c.unlocked(attrs)
	if err != nil {
		return nil, err
	}
	session, err := c.openSession()
	if err != nil {
		return nil, err
	}
	defer c.closeSession(session)
	// The oldest: two launches may have made one each, maybe in the same second.
	if len(items) > 1 {
		slices.SortFunc(items, func(a, b dbus.ObjectPath) int {
			return cmp.Or(cmp.Compare(c.created(a), c.created(b)), cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
		})
	}
	var sealed secret
	if err := c.call(items[0], ifaceItem+".GetSecret", []any{session.path}, &sealed); err != nil {
		return nil, err
	}
	text, err := session.open(sealed)
	if err != nil {
		return nil, err
	}
	defer clear(text)
	key := make([]byte, base64.StdEncoding.DecodedLen(len(text)))
	n, err := base64.StdEncoding.Decode(key, text)
	if err != nil || n != keySize {
		// Not quoted: it is the secret.
		return nil, errors.New("keyring: the item of Retyc holds something else")
	}

	return key[:n], nil
}

func (c *secretClient) created(item dbus.ObjectPath) uint64 {
	v, _ := c.property(item, ifaceItem, "Created")
	at, _ := v.(uint64)

	return at
}

// unlocked returns the items of these attributes, never none, once they can be
// read: the service asks the user to unlock what is locked.
func (c *secretClient) unlocked(attrs map[string]string) ([]dbus.ObjectPath, error) {
	open, locked, err := c.search(attrs)
	switch {
	case err != nil:
		return nil, err
	case len(open) > 0:
		return open, nil
	case len(locked) > 0:
		return locked, c.unlock(locked...)
	}
	// A locked collection may not tell what it holds.
	collection, err := c.defaultCollection()
	if err != nil {
		return nil, err
	}
	isLocked, err := c.property(collection, ifaceCollect, "Locked")
	if err != nil {
		return nil, err
	}
	if isLocked == true {
		if err := c.unlock(collection); err != nil {
			return nil, err
		}
		if open, _, err = c.search(attrs); err != nil {
			return nil, err
		}
	}
	if len(open) == 0 {
		return nil, errNoKey
	}

	return open, nil
}

func (c *secretClient) search(attrs map[string]string) (open, locked []dbus.ObjectPath, err error) {
	err = c.call(secretsPath, ifaceService+".SearchItems", []any{attrs}, &open, &locked)

	return open, locked, err
}

// defaultCollection returns the default collection, errNoCollection when there
// is none.
func (c *secretClient) defaultCollection() (dbus.ObjectPath, error) {
	var path dbus.ObjectPath
	if err := c.call(secretsPath, ifaceService+".ReadAlias", []any{defaultAlias}, &path); err != nil {
		return "", err
	}
	if path == noObject || path == "" {
		return "", errNoCollection
	}

	return path, nil
}

// create stores a new key, unless there is one.
func (c *secretClient) create(attrs map[string]string) ([]byte, error) {
	if key, err := c.load(attrs); !errors.Is(err, errNoKey) && !errors.Is(err, errNoCollection) {
		return key, err
	}
	collection, err := c.defaultCollection()
	if errors.Is(err, errNoCollection) {
		collection, err = c.newCollection()
	}
	if err == nil {
		err = c.unlock(collection)
	}
	if err != nil {
		return nil, err
	}
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	defer clear(key)
	if err := c.store(collection, attrs, key); err != nil {
		return nil, err
	}

	// Read again: it is the one that serves from now on, or the one another
	// process made meanwhile.
	return c.load(attrs)
}

// store adds an item that holds key, as a text: not every service keeps bytes as
// they are.
func (c *secretClient) store(collection dbus.ObjectPath, attrs map[string]string, key []byte) error {
	session, err := c.openSession()
	if err != nil {
		return err
	}
	defer c.closeSession(session)
	text := base64.StdEncoding.AppendEncode(nil, key)
	defer clear(text)
	sealed, err := session.seal(text)
	if err != nil {
		return err
	}
	var item, prompt dbus.ObjectPath
	if err := c.call(collection, ifaceCollect+".CreateItem", []any{map[string]dbus.Variant{
		ifaceItem + ".Label":      dbus.MakeVariant("Retyc"),
		ifaceItem + ".Attributes": dbus.MakeVariant(attrs),
	}, sealed, false}, &item, &prompt); err != nil {
		return err
	}
	_, err = c.prompt(prompt)

	return err
}

// newCollection makes the default collection: the service asks the user for its
// password.
func (c *secretClient) newCollection() (dbus.ObjectPath, error) {
	var path, prompt dbus.ObjectPath
	if err := c.call(secretsPath, ifaceService+".CreateCollection", []any{
		map[string]dbus.Variant{ifaceCollect + ".Label": dbus.MakeVariant("Default")}, defaultAlias,
	}, &path, &prompt); err != nil {
		return "", err
	}
	result, err := c.prompt(prompt)
	if err != nil {
		return "", err
	}
	if made, ok := result.Value().(dbus.ObjectPath); ok {
		path = made
	}
	if path == noObject || path == "" {
		return "", errors.New("keyring: no collection was made")
	}

	return path, nil
}

// unlock unlocks collections or items; one that is not locked is no error.
func (c *secretClient) unlock(paths ...dbus.ObjectPath) error {
	var done []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := c.call(secretsPath, ifaceService+".Unlock", []any{paths}, &done, &prompt); err != nil {
		return err
	}
	_, err := c.prompt(prompt)

	return err
}

// errMayRemain is the error of a removal that a locked collection prevents from
// knowing: oo7 names nothing of what is locked. The user is not asked to unlock
// it for a key that may not be there.
var errMayRemain = errors.New("keyring: locked, it may still hold the key")

// remove deletes the items of these attributes that the service names; none is
// no error. Only one that is locked asks the user to unlock it.
func (c *secretClient) remove(attrs map[string]string) error {
	open, locked, err := c.search(attrs)
	if err != nil {
		return err
	}
	if len(open)+len(locked) == 0 {
		return c.nothingLocked()
	}
	if err := c.erase(open); err != nil || len(locked) == 0 {
		return err
	}
	if err := c.unlock(locked...); err != nil {
		return err
	}

	return c.erase(locked)
}

// nothingLocked returns errMayRemain when the default collection is locked.
func (c *secretClient) nothingLocked() error {
	collection, err := c.defaultCollection()
	if errors.Is(err, errNoCollection) {
		return nil
	}
	if err != nil {
		return err
	}
	locked, err := c.property(collection, ifaceCollect, "Locked")
	if err == nil && locked == true {
		err = errMayRemain
	}

	return err
}

// erase deletes items that are not locked.
func (c *secretClient) erase(items []dbus.ObjectPath) error {
	for _, item := range items {
		var prompt dbus.ObjectPath
		if err := c.call(item, ifaceItem+".Delete", nil, &prompt); err != nil {
			return err
		}
		if _, err := c.prompt(prompt); err != nil {
			return err
		}
	}

	return nil
}

// prompt lets the service ask the user something, and waits for the answer.
// Dismissed, or without an answer in time, it is errRefused. Without a prompt
// there is nothing to ask.
func (c *secretClient) prompt(path dbus.ObjectPath) (dbus.Variant, error) {
	none := dbus.Variant{}
	if path == noObject || path == "" {
		return none, nil
	}
	signals := make(chan *dbus.Signal, 16)
	c.conn.Signal(signals)
	defer c.conn.RemoveSignal(signals)
	// Before the question: its answer must not be missed.
	for _, match := range [][]dbus.MatchOption{
		{dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(ifacePrompt), dbus.WithMatchMember("Completed")},
		{
			dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
			dbus.WithMatchArg(0, secrets),
		},
	} {
		if err := c.conn.AddMatchSignal(match...); err != nil {
			return none, keyringError(err)
		}
		defer func() { _ = c.conn.RemoveMatchSignal(match...) }()
	}
	if err := c.call(path, ifacePrompt+".Prompt", []any{""}); err != nil {
		return none, err
	}

	return c.completed(path, signals)
}

// completed returns the answer to the prompt path, which signals bring.
func (c *secretClient) completed(path dbus.ObjectPath, signals <-chan *dbus.Signal) (dbus.Variant, error) {
	none := dbus.Variant{}
	late := time.NewTimer(c.answer)
	defer late.Stop()
	for {
		var s *dbus.Signal
		select {
		case s = <-signals:
		case <-late.C:
			_ = c.call(path, ifacePrompt+".Dismiss", nil) // what closing the connection does too

			return none, fmt.Errorf("keyring: %w: no answer", errRefused)
		}
		switch {
		case s == nil:
			return none, errors.New("keyring: the session bus is gone")
		case s.Name == "org.freedesktop.DBus.NameOwnerChanged" && len(s.Body) > 0 && s.Body[0] == secrets:
			return none, errors.New("keyring: the service stopped before the answer")
		case s.Path != path || s.Name != ifacePrompt+".Completed" || len(s.Body) < 2:
		case s.Body[0] == true:
			return none, fmt.Errorf("keyring: %w", errRefused)
		default:
			result, _ := s.Body[1].(dbus.Variant)

			return result, nil
		}
	}
}

// serviceError is an error a service answered, by its name on the bus: its
// text may quote what the service was given.
type serviceError string

func (e serviceError) Error() string { return "keyring: " + string(e) }

// keyringError returns err, without the text a service wrote.
func keyringError(err error) error {
	if e, ok := errors.AsType[dbus.Error](err); ok {
		return serviceError(e.Name)
	}
	if err != nil {
		return fmt.Errorf("keyring: %w", err)
	}

	return nil
}

// isBusError reports whether err is one of the errors names of the bus.
func isBusError(err error, names ...string) bool {
	e, ok := errors.AsType[serviceError](err)

	return ok && slices.Contains(names, string(e))
}
