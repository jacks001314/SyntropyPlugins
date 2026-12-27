# SyntropyPlugins

Syntropy 官方 V2 插件、插件作者 SDK 和可复现构建工具的独立仓库。

## 目录

```text
plugins/ai-teacher-board/   AI 教师黑板
plugins/binance-trader/     Binance Spot Testnet 参考插件
sdk/plugin-go/              Go 插件进程 SDK
tooling/syp/                .syp pack、verify 与签名工具
docs/protocol-v2.md         语言无关 JSONL v2 协议
tools/plugins.mjs           统一验证与多平台构建入口
```

Syntropy 的 Master、Node、Desktop 和安装时最终校验仍由核心仓库维护。本仓库只生产可以被核心平台验证和运行的插件制品。

## 插件视图

V2 插件是独立长驻应用，不再复用宿主的对话框或任务消息链路。manifest 的 `views[]` 必须声明至少一个 `kind: app` 的 HTML 入口，例如 `ui/index.html`。`client.js`、`mount(context)` 与 `agent-handoff.js` 的旧式宿主注入已经移除。

插件页面以独立 Webview 载入，拥有自己的 HTML、CSS、状态与消息处理。页面通过宿主注入的最小 preload 调用插件自身的方法：

```js
await window.syntropyPluginApp.invoke("teacher.chat_send", { content: "..." }, { signal })
```

`invoke` 支持 `signal`、`onEvent` 与显式 `requestId`。插件页面不接触 App Server token、安装密钥或任务上下文。界面可调用哪些方法由 manifest 的 `app.api` 声明，运行时仍由平台按主键与显式授权校验。

插件自有对话（例如 AI 教师黑板的“和老师对话”）保存到插件自己的 SQLite，再由插件进程调用 `host_request` 的 `model.stream` 能力增量取得回复，并通过 `event` 帧把 `delta` 推给页面。停止按钮会沿 `cancel` 帧取消本次模型调用，已生成的部分回复仍会落库。该链路不经过 Composer、任务对话区或任何绑定的 Agent 任务。

## 本地开发

要求 Go 1.26.11+ 和 Node.js 22+。仓库根的 `go.work` 只用于联调各模块；插件源码不再依赖 Syntropy 核心仓库的相对路径。

```powershell
npm run verify
npm run build
```

`verify` 会对 SDK、制品工具和两个插件逐模块执行格式检查、`go vet` 与测试，同时检查每个插件的 manifest、HTML 视图入口以及是否残留旧式客户端模块。

`build` 在验证通过后交叉编译：

- `windows/amd64`
- `linux/amd64`
- `darwin/arm64`

输出位于 `dist/`：

```text
dist/
  ai-teacher-board-0.3.2.syp
  binance-trader-0.2.0.syp
  catalog.json
  staging/...
```

每个 `.syp` 都会被重复打包并比较 SHA-256，以确认相同 staging 输入产生确定性归档；随后再执行完整 verify。

## 签名

开发环境可以安装明确确认过的未签名制品。正式发布应在本地构建后使用离线密钥签名：

```powershell
go run ./tooling/syp/cmd/syntropy-plugin keygen --private publisher-private.pem --public publisher-public.pem
go run ./tooling/syp/cmd/syntropy-plugin sign --input dist/ai-teacher-board-0.3.2.syp --key publisher-private.pem --output dist/ai-teacher-board-0.3.2.syp.sig.json
go run ./tooling/syp/cmd/syntropy-plugin verify-signature --input dist/ai-teacher-board-0.3.2.syp --signature dist/ai-teacher-board-0.3.2.syp.sig.json --key publisher-public.pem
```

不要把私钥提交进 Git。

## 版本与发布

- Go SDK 使用子模块标签：`sdk/plugin-go/vX.Y.Z`；当前插件依赖 `v0.1.0`。
- 制品工具使用子模块标签：`tooling/syp/vX.Y.Z`。
- 官方插件发布使用仓库标签：`plugin-vX.Y.Z`。维护者在本机运行 `npm run verify`、`npm run build` 和签名校验后，用 `gh release create` 上传 `.syp`、签名与 `catalog.json`。
- manifest 的插件版本必须在发布前同步更新；不同插件需要独立版本节奏时使用 `plugin-<name>-vX.Y.Z`。

## 其他语言

V2 运行协议是语言无关的。其他语言可以直接实现 [protocol-v2](docs/protocol-v2.md)，或在 `sdk/` 下增加自己的 SDK。制品仍必须提供 manifest、`agent.md`、SVG/PNG/WebP 图标、独立 HTML 视图和对应平台可执行入口。
