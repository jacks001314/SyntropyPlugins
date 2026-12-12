# Plugin Runtime JSONL Protocol v1

V2 插件是由 Syntropy Node 启动的独立进程。进程通过 stdin 接收请求，通过 stdout 返回逐行 JSON；诊断日志只能写 stderr。

## Ready

进程完成初始化后必须首先输出：

```json
{"type":"ready","protocolVersion":1,"pluginId":"publisher.plugin","version":"1.0.0","instanceId":"instance-1"}
```

## Request

Node 每次写入一个完整请求：

```json
{"type":"request","id":"request-1","method":"plugin.health","params":{}}
```

`type`、`id` 和 `method` 必填。插件必须按 `id` 返回一次响应；manifest 未声明的方法不会由平台授权给 Agent 或 UI。

## Response

成功：

```json
{"type":"response","id":"request-1","ok":true,"result":{"status":"healthy"}}
```

失败：

```json
{"type":"response","id":"request-1","ok":false,"error":"method not found"}
```

错误文本不得包含凭据、密钥、访问令牌或内部堆栈。

## Lifecycle

- `plugin.health` 必须返回可序列化的健康状态。
- `plugin.shutdown` 必须先返回成功响应，再停止读取 stdin 并退出。
- stdin 关闭时插件应结束进程。
- 每条 stdout 消息必须是单行 UTF-8 JSON；不得向 stdout 写普通日志。
- 单条请求上限由平台控制，SDK 当前按 1 MiB 输入帧处理。

## Packaging

语言实现不受限制，但 manifest 的每个平台入口必须是 Node 可直接启动的自包含文件。Python、Node.js、Java 和 .NET 插件应随制品提供独立 runtime 或发布成 self-contained 可执行程序，不能假设工作节点已安装解释器。

制品根目录必须包含非空 UTF-8 `agent.md`，manifest 必须声明 `agent.instructions: agent.md`。宿主可以读取字段引入前发布的历史制品，但官方构建工具不会再用省略字段来兼容旧 Node，Syntropy 客户端与 Node 应整体升级。

