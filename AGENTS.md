# 开发与发布约定

- 功能、优化和缺陷先建立 GitHub Issue，再使用独立分支实现。
- `plugins/` 存放官方插件产品；`sdk/` 存放作者 SDK；`tooling/` 存放制品工具。
- 每个 V2 插件必须包含合法的 `syntropy.plugin.yaml`、非空 UTF-8 `agent.md` 和全部声明入口。
- Go 代码必须通过 `gofmt`、`go vet` 和模块内 `go test ./...`。
- 提交前运行 `node tools/plugins.mjs verify`；发布制品前运行 `node tools/plugins.mjs build`。
- `.syp`、签名、临时 staging 和真实密钥不得提交源码；发布物通过 GitHub Release 交付。
- 生产签名私钥只能来自 CI Secret 或离线签名环境，禁止写入仓库和日志。

