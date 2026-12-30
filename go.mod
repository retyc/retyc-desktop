module github.com/retyc/retyc-desktop

go 1.27.0

toolchain go1.27.4

require (
	filippo.io/age v1.3.2
	github.com/retyc/retyc-cli v1.7.3
	github.com/retyc/retyc-cli/core v1.7.3
	github.com/tc-hib/winres v0.3.1
	github.com/wailsapp/wails/v3 v3.1.0
	github.com/winfsp/cgofuse v1.6.0
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/net v0.64.0
	golang.org/x/oauth2 v0.38.0
	golang.org/x/sys v0.50.0
	golang.org/x/term v0.48.0
)

require (
	filippo.io/hpke v0.4.0 // indirect
	git.sr.ht/~jackmordaunt/go-toast/v2 v2.0.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/coder/websocket v1.8.14 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/nfnt/resize v0.0.0-20180221191011-83c6a9932646 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel v1.47.0 // indirect
	go.opentelemetry.io/otel/log v1.47.0 // indirect
	go.opentelemetry.io/otel/metric v1.47.0 // indirect
	go.opentelemetry.io/otel/trace v1.47.0 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/image v0.45.0 // indirect
)

replace github.com/retyc/retyc-cli => /home/triplestack/dev/RETYC/retyc_cli

replace github.com/retyc/retyc-cli/core => /home/triplestack/dev/RETYC/retyc_cli/core
