# SyntropyPlugins

Syntropy 官方 V2 插件、插件作者 SDK 和可复现构建工具的独立仓库。

## 目录

```text
plugins/ai-teacher-board/   AI 教师黑板
plugins/binance-trader/     Binance Spot Testnet 参考插件
sdk/plugin-go/              Go 插件进程 SDK
tooling/syp/                .syp pack、verify 与签名工具
docs/protocol-v1.md         语言无关 JSONL 协议
tools/plugins.mjs           统一验证与多平台构建入口
```

Syntropy 的 Master、Node、Desktop 和安装时最终校验仍由核心仓库维护。本仓库只生产可以被核心平台验证和运行的插件制品。

## 插件视图

需要在 Desktop 标签页打开界面的插件，在 manifest 的 `views[].entry` 中声明相对插件包的 `.js` 或 `.mjs` 客户端模块。入口必须导出 `mount(context)`，并通过 `context.root`、`context.call(method, params)`、`context.assetUrl(path)` 与 `context.signal` 使用宿主提供的 ShadowRoot、能力调用、静态资源和生命周期。

`mount` 可以返回同步或异步 cleanup。宿主关闭标签页、替换插件版本或释放视图时会调用 cleanup，插件应在这里停止计时器、语音、异步刷新并清理 `context.root`。HTML view entry 会被 manifest 校验器拒绝。

## 本地开发

要求 Go 1.26.11+ 和 Node.js 22+。仓库根的 `go.work` 只用于联调各模块；插件源码不再依赖 Syntropy 核心仓库的相对路径。

```powershell
npm run verify
npm run build
```

`verify` 会对 SDK、制品工具和两个插件逐模块执行格式检查、`go vet` 与测试。

`build` 在验证通过后交叉编译：

- `windows/amd64`
- `linux/amd64`
- `darwin/arm64`

输出位于 `dist/`：

```text
dist/
  ai-teacher-board-0.2.0.syp
  binance-trader-0.1.2.syp
  catalog.json
  staging/...
```

每个 `.syp` 都会被重复打包并比较 SHA-256，以确认相同 staging 输入产生确定性归档；随后再执行完整 verify。

## 签名

开发环境可以安装明确确认过的未签名制品。正式发布应在本地构建后使用离线密钥签名：

```powershell
go run ./tooling/syp/cmd/syntropy-plugin keygen --private publisher-private.pem --public publisher-public.pem
go run ./tooling/syp/cmd/syntropy-plugin sign --input dist/ai-teacher-board-0.2.0.syp --key publisher-private.pem --output dist/ai-teacher-board-0.2.0.syp.sig.json
go run ./tooling/syp/cmd/syntropy-plugin verify-signature --input dist/ai-teacher-board-0.2.0.syp --signature dist/ai-teacher-board-0.2.0.syp.sig.json --key publisher-public.pem
```

不要把私钥提交进 Git。

## 版本与发布

- Go SDK 使用子模块标签：`sdk/plugin-go/vX.Y.Z`；当前插件依赖 `v0.1.0`。
- 制品工具使用子模块标签：`tooling/syp/vX.Y.Z`。
- 官方插件发布使用仓库标签：`plugin-vX.Y.Z`。维护者在本机运行 `npm run verify`、`npm run build` 和签名校验后，用 `gh release create` 上传 `.syp`、签名与 `catalog.json`。
- manifest 的插件版本必须在发布前同步更新；不同插件需要独立版本节奏时使用 `plugin-<name>-vX.Y.Z`。

## 其他语言

V2 运行协议是语言无关的。其他语言可以直接实现 [protocol-v1](docs/protocol-v1.md)，或在 `sdk/` 下增加自己的 SDK。制品仍必须提供 manifest、`agent.md`、SVG/PNG/WebP 图标、UI 和对应平台可执行入口。

