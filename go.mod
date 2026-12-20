module mediarenamer

go 1.24.7

replace github.com/jchv/go-webview2 => ./third_party/go-webview2

replace github.com/jchv/go-winloader => ./third_party/go-winloader

replace golang.org/x/sys => ./third_party/golang-x-sys

require (
	github.com/jchv/go-webview2 v0.0.0-00010101000000-000000000000
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1
	github.com/webview/webview_go v0.0.0-00010101000000-000000000000
	golang.org/x/sys v0.0.0-20210218145245-beda7e5e158e
)

replace github.com/webview/webview_go => ./third_party/webview_go
