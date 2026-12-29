module github.com/Scrollout/scrollout-f2/tools

go 1.27.5

tool (
	github.com/Scrollout/scrollout-f2/tools/ignoredvalues
	github.com/Scrollout/scrollout-f2/tools/sqltext
	golang.org/x/vuln/cmd/govulncheck
)

require (
	github.com/sqlc-dev/oliphant v0.2.1
	golang.org/x/tools v0.54.0
)

require (
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/telemetry v0.0.0-20261209163622-71384a4e5764 // indirect
	golang.org/x/vuln v1.11.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)
