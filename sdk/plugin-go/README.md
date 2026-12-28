# Syntropy Plugin SDK for Go

Go 插件进程对 Runtime JSONL Protocol v2 的封装，支持多路复用、流式事件、取消和宿主能力调用。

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

## 能力

- `Serve` 为每个请求启动独立 goroutine，响应按 `id` 乱序返回；重复 `id` 会被拒绝。
- `Emit(ctx, event, seq, data, done)` 在请求处理期间发送 `event` 帧。
- `CallHost(ctx, HostRequest{Capability, Method, Params}, onEvent)` 发出带 `requestId` 的 `host_request`，并处理 `host_event`、`host_response`、超时和取消。Node 因所属 app 请求取消而返回的 `plugin host request canceled` 会被归一为 `context.Canceled`，即使 `host_response` 先于 `cancel` 帧到达。
- `AgentChat(ctx, params, onEvent)` / `AgentRun(ctx, params, onEvent)` / `AgentCancel(ctx, requestID)` 是对 `CallHost` 的便捷封装，分别调用 Node 本地 `agent.chat`（无工具问答）、`agent.run`（完整 Agent loop，可回调 `agent.tools`）和 `agent.cancel`（取消运行中的回合）。
- `cancel` 帧取消对应请求的 context；`plugin.shutdown` 先回响应，再等待 in-flight 请求收尾。

SDK 提供 ready、`plugin.health`、`plugin.shutdown`、请求分发、宿主能力调用和统一响应封装，不负责 manifest、`agent.md`、HTML 视图、安装或部署。插件 manifest 使用 `agent.chat` / `agent.run` / `agent.cancel` 时，需要在 `permissions` 中声明对应权限。完整帧格式见 [protocol-v2](../../docs/protocol-v2.md)。
