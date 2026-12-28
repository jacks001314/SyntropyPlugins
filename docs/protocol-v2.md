# Plugin Runtime JSONL Protocol v2

V2 插件是由 Syntropy Node 启动的独立长期进程。进程通过 stdin 接收逐行 JSON 帧，通过 stdout 返回逐行 JSON；诊断日志只能写 stderr。一个连接可以并发承载多个请求，响应与事件通过 `id` 关联。

## Ready

进程完成初始化后必须首先输出：

```json
{"protocolVersion":2,"type":"ready","pluginId":"publisher.plugin","version":"1.0.0","instanceId":"instance-1","capabilities":["multiplex","stream","cancel","host"]}
```

## Request

Node 每次写入一个完整请求：

```json
{"protocolVersion":2,"type":"request","id":"request-1","method":"teacher.chat_send","params":{"content":"什么是特征值？"}}
```

`type`、`id` 和 `method` 必填。同一 `id` 在未完成时重复出现应被拒绝。服务可以实现为每个请求启动独立 goroutine，从而允许响应乱序返回。manifest 未声明的方法不会由平台授权给 Agent 或 UI。

## Response

成功：

```json
{"protocolVersion":2,"type":"response","id":"request-1","ok":true,"result":{"ok":true}}
```

失败：

```json
{"protocolVersion":2,"type":"response","id":"request-1","ok":false,"error":"method not found"}
```

错误文本不得包含凭据、密钥、访问令牌或内部堆栈。

## Stream and cancel

长任务或流式模型输出可以用事件帧推进：

```json
{"protocolVersion":2,"type":"event","id":"request-2","event":"delta","seq":1,"data":{"text":"特征值"},"done":false}
```

```json
{"protocolVersion":2,"type":"cancel","id":"request-2"}
```

`cancel` 取消对应请求的 context；SDK 会等待 in-flight 请求收尾后再退出。当前事件帧是本连接内的实时传输，不承诺跨重连持久重放。

## Host capability calls

插件进程通过 `host_request` 调用宿主授予的能力，`requestId` 用于把能力调用绑定回当前正在处理的 app 请求与 principal：

```json
{"protocolVersion":2,"type":"host_request","requestId":"host-1","capability":"model","method":"complete","params":{"messages":[{"role":"user","content":"hi"}]}}
```

宿主用 `host_response` 返回，期间可以发送 `host_event` 事件：

```json
{"protocolVersion":2,"type":"host_response","requestId":"host-1","ok":true,"result":{"text":"..."}}
```

```json
{"protocolVersion":2,"type":"host_event","requestId":"host-1","event":"delta","seq":1,"data":{"text":"..."}}
```

Master 对 `model.*`、`files.*`、`notify.*`、`schedule.*` 调用按 manifest 权限与 principal 授权校验；`agent.*` 由 Node 本地执行并按同样的 manifest 权限与当前 UI 授权校验；`host.*` 是节点本地能力，不能经 Master 代理。模型 provider 凭据只留在 Node，不进入插件进程、env 或任何帧。

取消所属 app 请求时，Node 可能先返回错误为 `plugin host request canceled` 的 `host_response`，再（或同时）发送应用级 `cancel` 帧。插件实现应把该错误视为取消，并自行决定是否保存取消前已经产生的部分结果；Go SDK 会把这种响应归一为 `context.Canceled`。

## Agent capability

除了兼容的 `model.*` 会话补全原语，插件可通过 Node 本地的 `agent` 能力执行完整的 Agent 回合。它与 `model.*` 的主要区别是：`agent.chat` 和 `agent.run` 在 Node 上用临时 `CODEX_HOME` 创建隔离的 Codex 线程，模型 provider 凭据只留在 Node（经控制面 desired state 注入），不进入插件进程、env 或帧；`agent.run` 还能把 `agent.tools` 回调给插件自己。

### `agent.chat`

简单的无工具问答。插件传完整 `messages` 或单条 `prompt`，Node 执行一轮不带工具动态目录的隔离线程并返回最终文本，同时在流式模式下发出 `delta`。输出长度由 Node 上当前模型 profile 与 provider 配置控制，每次调用不提供单独的 `maxOutputTokens`。

```json
{"protocolVersion":2,"type":"host_request","requestId":"chat-1","capability":"agent","method":"chat","params":{"messages":[{"role":"system","content":"简洁回答"},{"role":"user","content":"什么是特征值？"}]}}
```

### `agent.run`

完整 Agent loop。Node 只向模型暴露 `call_v2_plugin` 一个动态工具；模型调用它时，Node 按当前安装所绑定的 Agent 身份、manifest `agent.tools` 与显式 grant 经 Node 本地网关回调插件方法，再把结果交回模型。

```json
{"protocolVersion":2,"type":"host_request","requestId":"run-1","capability":"agent","method":"run","params":{"prompt":"读取学习进度并给出下一步计划"}}
```

### `agent.cancel`

主动取消运行中的 `agent.chat` / `agent.run`。可用参数中的 `requestId` 指定目标 app 请求；省略时使用当前 `host_request` 的 `requestId`。返回值 `{"canceled":true}` 表示找到并取消了一个在途回合，否则返回 `{"canceled":false}`。

```json
{"protocolVersion":2,"type":"host_request","requestId":"cancel-1","capability":"agent","method":"cancel","params":{"requestId":"run-1"}}
```

### 事件、权限与身份

- `agent.chat` 与 `agent.run` 在执行期间可发 `host_event`：`turn.started`、`delta`（`data` 为 `{"text":"..."}`）、`turn.completed`、`turn.failed`；最终 `host_response.result` 为 `{"text":"最终文本","model":"...","streamed":true}`。
- manifest 必须在 `permissions.required` 或 `permissions.optional` 中声明具体的 `agent.chat` / `agent.run` / `agent.cancel`，`agent.*` 或 `*` 也可用于声明整组；未声明的方法由 Node 直接拒绝。
- 调用始终发生在 app 请求上下文中。Node 从已验证的连接绑定 user principal 与 active generation/digest/instance，并再次核对当前 UI grant 是否包含 `agent.<method>`；插件不能在 params 里伪造 installation、digest、generation、agent ID 或 principal。
- `agent.run` 的工具回调使用该安装绑定的 Agent grant，只允许命中 manifest `agent.tools` 中声明的 method；未绑定、歧义或未授权的 grant 一律拒绝。
- `agent.cancel` 或应用级 `cancel` 帧会传播到运行中的 Codex 线程；SDK 把取消归一为 `context.Canceled`，插件应自行决定是否保存已生成的部分结果。
- `model.complete` / `model.complete_text` / `model.stream` / `model.stream_text` 继续保留为 Master 侧兼容路径，适合不需要 Node Agent 运行时的轻量补全；新插件优先使用 `agent.chat` / `agent.run`。

## Lifecycle

- `plugin.health` 必须返回可序列化的健康状态。
- `plugin.shutdown` 必须先返回成功响应，再停止读取 stdin、等待 in-flight 请求并退出。
- stdin 关闭时插件应结束进程。
- 每条 stdout 消息必须是单行 UTF-8 JSON；不得向 stdout 写普通日志。
- manifest 的 `app.api` 列出 UI 可调用的方法；`agent.tools` 列出 Agent 可调用的工具，两者都受权限校验约束。
- 单条请求上限由平台控制，SDK 当前按 1 MiB 输入帧处理。
- manifest 声明包内相对 `icon`，格式为 SVG、PNG 或 WebP，最大 256 KiB；扩展名必须与文件内容一致。
- manifest 的 `views` 至少包含一个 `kind: app`、`entry: ui/index.html` 的独立 HTML 视图。

## Packaging

语言实现不受限制，但 manifest 的每个平台入口必须是 Node 可直接启动的自包含文件。Python、Node.js、Java 和 .NET 插件应随制品提供独立 runtime 或发布成 self-contained 可执行程序，不能假设工作节点已安装解释器。
