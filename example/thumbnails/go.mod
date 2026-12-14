module github.com/yourorg/thumbnails

go 1.26.0

// The example's shared modules are not published; a real service requires
// released versions and has no replace directives.
replace github.com/yourorg/common => ../common

require github.com/yourorg/common v0.0.0-00010101000000-000000000000

require go.yaml.in/yaml/v3 v3.0.6 // indirect
