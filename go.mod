module github.com/NullPunktsystems/Aperture

go 1.26.0

require (
	gioui.org v0.10.3
	github.com/NullPunktsystems/Gongjang-core v1.23.1
)

require (
	gioui.org/shader v1.0.9 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	golang.org/x/exp/shiny v0.0.0-20250408133849-7e4ce0ab07d0 // indirect
	golang.org/x/image v0.26.0 // indirect
	golang.org/x/net v0.48.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.32.0 // indirect
)

// Local Stage 1 Gongjang-core (4efb21c); switch to `go get github.com/NullPunktsystems/Gongjang-core@v1.24.0` once Gate 0 push is approved.
replace github.com/NullPunktsystems/Gongjang-core => /mnt/bigdrive/Projects/gongjang-core
