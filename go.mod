module github.com/kazz187/rex-peco

go 1.23.12

require (
	github.com/kazz187/rex-sdk-go v0.0.0
	golang.org/x/term v0.30.0
)

require golang.org/x/sys v0.31.0 // indirect

replace github.com/kazz187/rex-sdk-go => ../rex-sdk-go
