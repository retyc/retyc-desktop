package fusefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"
	"golang.org/x/oauth2"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/crypto"
	"github.com/retyc/retyc-cli/core/service"
	"github.com/retyc/retyc-cli/core/vfs"
)

// The fake of the dataroom API the tests run against. retyc-cli exports no
// test helper (its fakes live in _test files), so this is a trimmed port of
// the one of its Linux driver (pkg/retycfs, fakeapi_test.go): real
// encryption, the listing and the lookup by name hash, the MIME table, the
// storage counters, the chunks, GET /dataroom/{id}, and the write routes the
// mount uses with files smaller than service.SmallUploadMaxSize (one request
// per upload). Every request is counted by kind; one the fake does not know
// is counted as "other" and answered 404.

// testChunkSize is the size the fake cuts the files a test puts there.
const testChunkSize = 64 << 10

type fakeNode struct {
	id      string
	kind    string // api.NodeTypeFolder or api.NodeTypeFile
	mime    string
	data    []byte
	version string
	mtime   time.Time
}

type fakeVersion struct {
	data []byte
	pub  string
	cut  int
}

func (v fakeVersion) chunkSize() int {
	if v.cut > 0 {
		return v.cut
	}

	return testChunkSize
}

type fakeDataroom struct {
	id, title string
	role      string
	identity  *age.HybridIdentity
	pub, salt string
	children  map[string]map[string]*fakeNode // parent ID ("" for the root) → name → node
}

type fakeAPI struct {
	t testing.TB

	mu        sync.Mutex
	datarooms map[string]*fakeDataroom
	order     []string
	versions  map[string]fakeVersion
	counts    map[string]int
	nextID    int
	cipher    map[string]string
	mimes     map[string]string
	// readOnly makes every write refused 403 DATAROOM_READ_ONLY, and GET
	// /dataroom/{id} answer writable false.
	readOnly bool
	// noStorage makes every upload refused for lack of room.
	noStorage bool
	// unauthorized makes every request refused 401 (a login revoked).
	unauthorized bool
	unexpected   []string
	// used and free are the storage counters.
	used, free int64
	// before, when set, sees every request that writes before it is
	// answered, with mu not held.
	before func(r *http.Request)
}

func newFakeAPI(t testing.TB) *fakeAPI {
	t.Helper()

	return &fakeAPI{
		t: t, datarooms: map[string]*fakeDataroom{}, versions: map[string]fakeVersion{},
		counts: map[string]int{}, cipher: map[string]string{}, mimes: map[string]string{},
		used: 3 << 30, free: 7 << 30,
	}
}

func (a *fakeAPI) dataroom(id, title, role string) *fakeDataroom {
	a.t.Helper()
	identity, err := crypto.GenerateKeyPair()
	if err != nil {
		a.t.Fatalf("GenerateKeyPair: %v", err)
	}
	dr := &fakeDataroom{
		id: id, title: title, role: role, identity: identity, pub: identity.Recipient().String(),
		salt: "salt-" + id, children: map[string]map[string]*fakeNode{},
	}
	a.mu.Lock()
	a.datarooms[id] = dr
	a.order = append(a.order, id)
	a.mu.Unlock()

	return dr
}

func (a *fakeAPI) newID(prefix string) string {
	a.nextID++

	return prefix + "-" + strconv.Itoa(a.nextID)
}

func (a *fakeAPI) put(dr *fakeDataroom, parent, name string, n fakeNode) *fakeNode {
	a.mu.Lock()
	defer a.mu.Unlock()
	n.id = a.newID("n")
	if n.mtime.IsZero() {
		n.mtime = time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC)
	}
	if n.kind == api.NodeTypeFile {
		n.version = a.newID("v")
		a.versions[n.version] = fakeVersion{data: n.data, pub: dr.pub}
	}
	if dr.children[parent] == nil {
		dr.children[parent] = map[string]*fakeNode{}
	}
	dr.children[parent][name] = &n

	return &n
}

func (a *fakeAPI) dir(dr *fakeDataroom, parent, name string) string {
	return a.put(dr, parent, name, fakeNode{kind: api.NodeTypeFolder}).id
}

func (a *fakeAPI) file(dr *fakeDataroom, parent, name string, data []byte) {
	a.put(dr, parent, name, fakeNode{kind: api.NodeTypeFile, data: data, mime: "text/plain"})
}

// content returns the content of the file name of parent, false when the API
// holds no such file.
func (a *fakeAPI) content(dr *fakeDataroom, parent, name string) ([]byte, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := dr.children[parent][name]
	if n == nil || n.kind != api.NodeTypeFile {
		return nil, false
	}

	return n.data, true
}

// node returns the node name of parent, nil when there is none.
func (a *fakeAPI) node(dr *fakeDataroom, parent, name string) *fakeNode {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := dr.children[parent][name]
	if n == nil {
		return nil
	}
	c := *n

	return &c
}

func (a *fakeAPI) count(kind string) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.counts[kind]
}

func (a *fakeAPI) others() []string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return slices.Clone(a.unexpected)
}

func (a *fakeAPI) setReadOnly(ro bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.readOnly = ro
}

func (a *fakeAPI) setNoStorage(v bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.noStorage = v
}

func hashOf(salt, value string) string {
	h := sha256.Sum256([]byte(salt + value))

	return hex.EncodeToString(h[:])
}

func (a *fakeAPI) encryptLocked(dr *fakeDataroom, value string) string {
	key := dr.id + "\x00" + value
	if enc, ok := a.cipher[key]; ok {
		return enc
	}
	enc, err := crypto.EncryptStringForKeys(value, []string{dr.pub})
	if err != nil {
		a.t.Errorf("EncryptStringForKeys: %v", err)
	}
	a.cipher[key] = enc

	return enc
}

func (a *fakeAPI) itemLocked(dr *fakeDataroom, parent, name string, n *fakeNode) map[string]any {
	node := map[string]any{
		"id": n.id, "type": n.kind, "name_enc": a.encryptLocked(dr, name), "name_hash": hashOf(dr.salt, name),
		"type_enc": nil, "parent_id": nil, "created_at": "2026-10-01T10:00:00Z",
	}
	if parent != "" {
		node["parent_id"] = parent
	}
	var version any
	if n.kind == api.NodeTypeFile {
		if n.mime != "" {
			node["mime_type_id"] = "mime-" + hashOf(dr.salt, n.mime)[:12]
		}
		if n.version != "" {
			cut := a.versions[n.version].chunkSize()
			version = map[string]any{
				"id": n.version, "node_id": n.id, "original_size": len(n.data),
				"chunk_count": (len(n.data) + cut - 1) / cut,
				"created_at":  "2026-10-02T09:00:00Z", "client_mtime": n.mtime.Format(time.RFC3339Nano),
			}
		}
	}

	return map[string]any{"node": node, "node_version": version}
}

func refuse(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (a *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	a.mu.Lock()
	readOnly, before, unauthorized := a.readOnly, a.before, a.unauthorized
	a.mu.Unlock()
	if unauthorized {
		refuse(w, http.StatusUnauthorized, `{"detail":"not authenticated"}`)

		return
	}
	if before != nil && r.Method != http.MethodGet {
		before(r)
	}
	isDataroom := len(parts) >= 2 && parts[0] == "dataroom"
	if readOnly && isDataroom && r.Method != http.MethodGet {
		w.Header().Set(api.ErrorCodeHeader, api.CodeDataroomReadOnly)
		refuse(w, http.StatusForbidden, `{"detail":"the dataroom is read-only"}`)

		return
	}
	if isDataroom && r.Method != http.MethodGet && a.write(w, r, parts) {
		return
	}
	if r.Method != http.MethodGet || !isDataroom {
		a.other(w, r)

		return
	}
	if len(parts) == 6 && parts[1] == "node" && parts[2] == "version" && parts[4] == "chunk" {
		a.chunk(w, parts[3], parts[5])

		return
	}
	a.mu.Lock()
	dr := a.datarooms[parts[1]]
	a.mu.Unlock()
	switch {
	case dr == nil:
		a.other(w, r)
	case len(parts) == 2:
		a.detail(w, dr)
	case len(parts) == 3 && parts[2] == "nodes":
		a.nodes(w, r, dr)
	case len(parts) == 3 && parts[2] == "mime-types":
		a.mimeTypes(w, dr)
	case len(parts) == 3 && parts[2] == "stats":
		a.stats(w)
	default:
		a.other(w, r)
	}
}

func (a *fakeAPI) other(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.counts["other"]++
	a.unexpected = append(a.unexpected, r.Method+" "+r.URL.Path)
	a.mu.Unlock()
	http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
}

// detail answers GET /dataroom/{id}, which vfs.FS.Access reads.
func (a *fakeAPI) detail(w http.ResponseWriter, dr *fakeDataroom) {
	a.mu.Lock()
	a.counts["detail"]++
	writable := !a.readOnly
	a.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": dr.id, "title": dr.title, "role": dr.role, "writable": writable, "created_at": "2026-10-01T10:00:00Z",
	})
}

func (a *fakeAPI) nodes(w http.ResponseWriter, r *http.Request, dr *fakeDataroom) {
	parent := r.URL.Query().Get("parent_id")
	hash := r.URL.Query().Get("name_hash")
	a.mu.Lock()
	if hash == "" {
		a.counts["listing"]++
	} else {
		a.counts["lookup"]++
	}
	names := make([]string, 0, len(dr.children[parent]))
	for name := range dr.children[parent] {
		names = append(names, name)
	}
	slices.Sort(names)
	items := []any{}
	for _, name := range names {
		if hash == "" || hashOf(dr.salt, name) == hash {
			items = append(items, a.itemLocked(dr, parent, name, dr.children[parent][name]))
		}
	}
	a.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "total": len(items), "pages": 1, "page": 1})
}

func (a *fakeAPI) mimeTypes(w http.ResponseWriter, dr *fakeDataroom) {
	a.mu.Lock()
	a.counts["mime"]++
	seen := map[string]bool{}
	rows := []any{}
	for _, children := range dr.children {
		for _, n := range children {
			if n.mime == "" || seen[n.mime] {
				continue
			}
			seen[n.mime] = true
			hash := hashOf(dr.salt, n.mime)
			rows = append(rows, map[string]any{
				"id": "mime-" + hash[:12], "hash": hash, "name_enc": a.encryptLocked(dr, n.mime),
			})
		}
	}
	a.mu.Unlock()
	_ = json.NewEncoder(w).Encode(rows)
}

func (a *fakeAPI) stats(w http.ResponseWriter) {
	a.mu.Lock()
	a.counts["stats"]++
	used, free := a.used, a.free
	a.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"files_count": 1, "versions_count": 1, "files_encrypted_size": 1,
		"storage_used": used, "storage_free": free,
	})
}

func (a *fakeAPI) chunk(w http.ResponseWriter, versionID, indexText string) {
	a.mu.Lock()
	a.counts["chunk"]++
	v, ok := a.versions[versionID]
	a.mu.Unlock()
	index, err := strconv.Atoi(indexText)
	cut := v.chunkSize()
	if !ok || err != nil || index < 0 || index*cut >= len(v.data) {
		http.Error(w, "Not Found", http.StatusNotFound)

		return
	}
	enc, err := crypto.EncryptBinaryForKey(v.data[index*cut:min((index+1)*cut, len(v.data))], v.pub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}
	_, _ = w.Write(enc)
}

// write answers the routes that change something, and reports whether the
// request was one of them.
func (a *fakeAPI) write(w http.ResponseWriter, r *http.Request, parts []string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	count := len(parts)
	switch {
	case r.Method == http.MethodPost && count == 4 && parts[2] == "node" && parts[3] == "file":
		a.createFileLocked(w, r, a.datarooms[parts[1]])
	case r.Method == http.MethodPost && count == 3 && parts[2] == "node" && a.datarooms[parts[1]] != nil:
		a.createNodeLocked(w, r, a.datarooms[parts[1]])
	case r.Method == http.MethodPut && count == 3 && parts[1] == "node":
		a.updateNodeLocked(w, r, parts[2])
	case r.Method == http.MethodPatch && count == 4 && parts[1] == "node" && parts[2] == "version":
		a.patchVersionLocked(w, r, parts[3])
	case r.Method == http.MethodDelete && count == 3 && parts[1] == "node":
		a.deleteNodeLocked(w, parts[2])
	default:
		return false
	}

	return true
}

func (a *fakeAPI) locateLocked(id string) (dr *fakeDataroom, parent, name string, n *fakeNode) {
	for _, dr := range a.datarooms {
		for parent, children := range dr.children {
			for name, n := range children {
				if n.id == id {
					return dr, parent, name, n
				}
			}
		}
	}

	return nil, "", "", nil
}

func (a *fakeAPI) nameLocked(dr *fakeDataroom, nameEnc string) string {
	name, err := crypto.DecryptToString(nameEnc, dr.identity)
	if err != nil {
		a.t.Errorf("a name the dataroom key does not decrypt: %v", err)
	}
	a.cipher[dr.id+"\x00"+name] = nameEnc

	return name
}

func (a *fakeAPI) mimeLocked(dr *fakeDataroom, hash, nameEnc string) (string, bool) {
	if hash == "" {
		return "", true
	}
	key := dr.id + "\x00" + hash
	if nameEnc != "" {
		name, err := crypto.DecryptToString(nameEnc, dr.identity)
		if err != nil {
			return "", false
		}
		a.mimes[key] = name

		return name, true
	}
	if name, ok := a.mimes[key]; ok {
		return name, true
	}
	for _, children := range dr.children {
		for _, n := range children {
			if n.mime != "" && hashOf(dr.salt, n.mime) == hash {
				return n.mime, true
			}
		}
	}

	return "", false
}

func (a *fakeAPI) createFileLocked(w http.ResponseWriter, r *http.Request, dr *fakeDataroom) {
	a.counts["create_file"]++
	if err := r.ParseMultipartForm(64 << 20); err != nil || dr == nil { //nolint:gosec // G120: test server
		refuse(w, http.StatusBadRequest, `{"detail":"bad request"}`)

		return
	}
	if a.noStorage {
		refuse(w, http.StatusBadRequest, `{"detail":"File size 12 exceeds maximum allowed storage size 0"}`)

		return
	}
	form := r.FormValue
	parent, name := form("parent_id"), a.nameLocked(dr, form("name_enc"))
	mime, ok := a.mimeLocked(dr, form("mime_hash"), form("mime_name_enc"))
	if !ok {
		refuse(w, http.StatusUnprocessableEntity, `{"detail":"`+api.DetailMimeTypeUnknown+`"}`)

		return
	}
	var data []byte
	if files := r.MultipartForm.File["upload_file"]; len(files) > 0 {
		f, _ := files[0].Open()
		enc, _ := io.ReadAll(f)
		plain, err := crypto.DecryptBinary(enc, dr.identity)
		if err != nil {
			a.t.Errorf("a chunk the dataroom key does not decrypt: %v", err)
		}
		data = plain
	}
	n := dr.children[parent][name]
	switch {
	case n == nil:
		n = &fakeNode{id: a.newID("n"), kind: api.NodeTypeFile}
		if dr.children[parent] == nil {
			dr.children[parent] = map[string]*fakeNode{}
		}
		dr.children[parent][name] = n
	case n.kind != api.NodeTypeFile || form("overwrite") != "true":
		refuse(w, http.StatusConflict, `{"detail":"Name hash conflict in a folder"}`)

		return
	}
	n.mime, n.data, n.version = mime, data, a.newID("v")
	if n.mtime, _ = time.Parse(time.RFC3339Nano, form("client_mtime")); n.mtime.IsZero() {
		n.mtime = time.Now().UTC().Truncate(time.Second)
	}
	a.versions[n.version] = fakeVersion{data: data, pub: dr.pub, cut: max(len(data), 1)}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(a.itemLocked(dr, parent, name, n))
}

func (a *fakeAPI) createNodeLocked(w http.ResponseWriter, r *http.Request, dr *fakeDataroom) {
	a.counts["create_node"]++
	var body struct {
		ParentID *string `json:"parent_id"`
		NameEnc  string  `json:"name_enc"`
		Type     string  `json:"type"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	parent := ""
	if body.ParentID != nil {
		parent = *body.ParentID
	}
	name := a.nameLocked(dr, body.NameEnc)
	if dr.children[parent][name] != nil {
		refuse(w, http.StatusConflict, `{"detail":"Name hash conflict in a folder"}`)

		return
	}
	n := &fakeNode{id: a.newID("n"), kind: body.Type}
	if dr.children[parent] == nil {
		dr.children[parent] = map[string]*fakeNode{}
	}
	dr.children[parent][name] = n
	_ = json.NewEncoder(w).Encode(a.itemLocked(dr, parent, name, n)["node"])
}

func (a *fakeAPI) updateNodeLocked(w http.ResponseWriter, r *http.Request, nodeID string) {
	a.counts["update"]++
	dr, parent, name, n := a.locateLocked(nodeID)
	if n == nil {
		refuse(w, http.StatusNotFound, `{"detail":"Node not found"}`)

		return
	}
	var body map[string]json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&body)
	text := func(field string) (value string) {
		_ = json.Unmarshal(body[field], &value)

		return value
	}
	nameEnc := text("name_enc")
	if nameEnc == "" {
		_, _ = io.WriteString(w, "{}")

		return
	}
	newName, newParent := a.nameLocked(dr, nameEnc), parent
	if _, moved := body["parent_id"]; moved {
		newParent = text("parent_id")
	}
	if holder := dr.children[newParent][newName]; holder != nil && holder != n {
		if string(body["replace"]) != "true" || holder.kind == api.NodeTypeFolder {
			refuse(w, http.StatusConflict, `{"detail":"Name hash conflict in a folder"}`)

			return
		}
	}
	delete(dr.children[parent], name)
	if dr.children[newParent] == nil {
		dr.children[newParent] = map[string]*fakeNode{}
	}
	dr.children[newParent][newName] = n
	_, _ = io.WriteString(w, "{}")
}

func (a *fakeAPI) patchVersionLocked(w http.ResponseWriter, r *http.Request, versionID string) {
	a.counts["patch"]++
	var body struct {
		ClientMtime string `json:"client_mtime"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, dr := range a.datarooms {
		for _, children := range dr.children {
			for _, n := range children {
				if n.version == versionID {
					n.mtime, _ = time.Parse(time.RFC3339Nano, body.ClientMtime)
					_, _ = io.WriteString(w, "{}")

					return
				}
			}
		}
	}
	refuse(w, http.StatusNotFound, `{"detail":"Version not found"}`)
}

func (a *fakeAPI) deleteNodeLocked(w http.ResponseWriter, nodeID string) {
	a.counts["delete"]++
	dr, parent, name, n := a.locateLocked(nodeID)
	if n == nil {
		refuse(w, http.StatusNotFound, `{"detail":"Node not found"}`)

		return
	}
	delete(dr.children[parent], name)
	a.dropTreeLocked(dr, n.id)
	w.WriteHeader(http.StatusNoContent)
}

func (a *fakeAPI) dropTreeLocked(dr *fakeDataroom, id string) {
	for _, n := range dr.children[id] {
		a.dropTreeLocked(dr, n.id)
	}
	delete(dr.children, id)
}

// logRecorder collects what the FS and the tree report.
type logRecorder struct {
	mu    sync.Mutex
	lines []string
}

func (l *logRecorder) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logRecorder) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return strings.Join(l.lines, "\n")
}

// harness is an FS over a fake API.
type harness struct {
	fs   *FS
	tree *vfs.FS
	api  *fakeAPI
	logs *logRecorder
}

// newHarness serves a over httptest and builds the tree and the FS over it,
// as the agent does but for the sessions, seeded with the keys of the fake.
// Everything is closed when the test ends.
func newHarness(t *testing.T, a *fakeAPI) *harness {
	t.Helper()
	srv := httptest.NewServer(a)
	t.Cleanup(srv.Close)
	client := api.New(srv.URL, "retyc-desktop-test/1.0",
		oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test", TokenType: "Bearer"}), false)
	logs := &logRecorder{}
	tree := vfs.New(client, TreeOptions(vfs.Options{
		Logf:     logs.logf,
		SpoolDir: t.TempDir(),
		ListDatarooms: func(context.Context) ([]vfs.Dataroom, error) {
			a.mu.Lock()
			defer a.mu.Unlock()
			list := make([]vfs.Dataroom, 0, len(a.order))
			for _, id := range a.order {
				dr := a.datarooms[id]
				list = append(list, vfs.Dataroom{ID: id, Title: dr.title, Role: dr.role})
			}

			return list, nil
		},
	}))
	a.mu.Lock()
	for id, dr := range a.datarooms {
		tree.SeedSession(id, &service.DataroomSession{Identity: dr.identity, PublicKey: dr.pub, NameSalt: dr.salt})
	}
	a.mu.Unlock()
	fs := New(tree, Options{Logf: logs.logf})
	t.Cleanup(func() {
		if err := fs.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
		_ = tree.Close()
		if others := a.others(); len(others) > 0 {
			t.Errorf("requests the fake does not know: %v", others)
		}
	})

	return &harness{fs: fs, tree: tree, api: a, logs: logs}
}
