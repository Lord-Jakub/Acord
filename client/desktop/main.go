package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The desktop app embeds the exact local static client bundle used by the web
// build. It never loads executable UI code from the selected Acord server.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := application.New(application.Options{
		Name:        "Acord",
		Description: "A federated community client",
		Services:    []application.Service{application.NewService(&VaultService{})},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Acord",
		Width:            1280,
		Height:           800,
		MinWidth:         760,
		MinHeight:        560,
		BackgroundColour: application.NewRGB(22, 23, 28),
		URL:              "/",
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
