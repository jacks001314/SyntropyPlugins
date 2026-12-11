# Syntropy Plugin SDK for Go

Go 插件进程对 Runtime JSONL Protocol v1 的轻量封装。

```go
server, err := pluginruntime.New(pluginruntime.Metadata{
	PluginID: "publisher.plugin",
	Version: "1.0.0",
	InstanceID: os.Getenv("SYNTROPY_PLUGIN_INSTANCE_ID"),
})
if err != nil {
	return err
}
server.Handle("example.query", handleQuery)
return server.Serve(ctx, os.Stdin, os.Stdout)
```

SDK 提供 ready、`plugin.health`、`plugin.shutdown`、请求分发和统一响应封装，不负责 manifest、`agent.md`、UI、安装或部署。

