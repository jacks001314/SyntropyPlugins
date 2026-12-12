package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ai_teacher_board/internal/service"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const version = service.Version

func main() {
	if len(os.Args) > 1 && os.Args[1] != "serve" {
		fmt.Fprintln(os.Stderr, "usage: ai-teacher-board [serve]")
		os.Exit(2)
	}
	instanceID := strings.TrimSpace(os.Getenv("SYNTROPY_PLUGIN_INSTANCE_ID"))
	if instanceID == "" {
		instanceID = "development"
	}
	server, err := pluginruntime.New(pluginruntime.Metadata{
		PluginID: service.PluginID, Version: version, InstanceID: instanceID,
	})
	if err != nil {
		fatal(err)
	}
	dataDirectory := strings.TrimSpace(os.Getenv("SYNTROPY_PLUGIN_DATA_DIR"))
	if dataDirectory == "" {
		dataDirectory = filepath.Join(".", ".ai-teacher-board")
	}
	database, err := storage.Open(filepath.Join(dataDirectory, "teacher.db"))
	if err != nil {
		fatal(err)
	}
	defer database.Close()
	teacher := service.New(database)
	teacher.Register(func(method string, handler func(context.Context, json.RawMessage) (any, error)) {
		server.Handle(method, pluginruntime.Handler(handler))
	})
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
