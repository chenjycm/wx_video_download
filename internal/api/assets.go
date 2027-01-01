package api

import (
	_ "embed"
)

//go:embed ui/index.html
var html_home []byte

//go:embed ui/preview.html
var preview_home []byte

//go:embed ui/filehelper.html
var filehelper_home []byte

//go:embed ui/appicon.png
var app_icon []byte

type Assets struct {
	HTMLHome       []byte
	HTMLPreview    []byte
	HTMLFilehelper []byte
	AppIcon        []byte
}

var files = &Assets{
	HTMLHome:       html_home,
	HTMLPreview:    preview_home,
	HTMLFilehelper: filehelper_home,
	AppIcon:        app_icon,
}
