module wg-turn-client

go 1.26.0

toolchain go1.26.12

require (
	github.com/jackc/pgx/v5 v5.11.0
	github.com/pion/dtls/v3 v3.1.14
	github.com/pion/transport/v4 v4.1.0
	golang.org/x/crypto v0.60.0
	golang.org/x/net v0.64.0
	golang.zx2c4.com/wireguard v0.0.0-20260522210424-ecfc5a8d5446
	wdtt.local/pathprobe v0.0.0
)

require (
	github.com/stretchr/testify v1.11.1 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/transport/v5 v5.0.0 // indirect
	golang.org/x/sync v0.17.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.zx2c4.com/wintun v0.0.0-20230126152724-0fa3db229ce2 // indirect
)

replace wdtt.local/pathprobe => ./pathprobe
