# Online Mermaid v1.2.0

Online Mermaid 是一个轻量、优雅、全功能包含的单二进制在线 Mermaid 流程图与图表编辑器，基于 Go 1.24 与 Vue 3 构建，前端生产资源全量内嵌在单个可执行文件中。

### ✨ 新特性：默认密码与首次登录强制改密
- **开箱即用，无需 CLI 预生成哈希**：启动时自动使用单管理员账号 `admin` 与默认初始密码 `Admin1984`，零配置即可直接部署启动。
- **首次登录强制改密**：默认密码哈希与改密状态（`admin_password_hash` / `admin_must_change_password`）持久化至 SQLite `app_settings` 表；完成改密前，后端会拦截所有业务接口并返回 `403 password_change_required`，仅放行会话查询、改密与退出登录。
- **新增改密接口与弹窗**：
  - 后端新增 `POST /api/auth/change-password`，校验同源请求、限流、原密码及新密码规则（8–72 字节且不可与原密码相同），先持久化再更新内存并通过会话轮换使其他设备的旧 Cookie 立即失效。
  - 前端新增 `ChangePasswordModal.vue`，首次登录直接展示不可关闭的强制改密弹窗（提供“退出登录”按钮，且不提前挂载工作区触发 403）；用户菜单新增“修改密码”入口，并支持监听 `403 password_change_required` 事件。
- **单用户设计不变**：继续保持单管理员账号模型，适合个人本地或私网部署。

### 🧹 精简与重构
- **单轨认证精简**：移除旧的 `hash-password` CLI 子命令、`--password-hash` / `ONLINE_MERMAID_ADMIN_PASSWORD_HASH` 参数及对应覆盖分支，SQLite `app_settings` 成为唯一密码来源。
- **依赖精简**：通过 `go mod tidy` 移除不再使用的直接依赖 `golang.org/x/term`。
- **忘记密码恢复**：删除 `app_settings` 表中的 `admin_password_hash` 与 `admin_must_change_password` 两行记录并重启服务即可恢复默认密码 `Admin1984`。

### 🧪 测试与发布改进
- 新增 `internal/db/auth_test.go` 与 `TestForcedPasswordChangeFlow` 集成测试，覆盖默认密码初始化、持久化重启、拦截与会话轮换逻辑。
- 新增 Playwright `e2e/global-setup.ts`，每次 E2E 运行均基于全新数据库真实走通首次登录强制改密流程。
- 优化 GitHub Actions Release 工作流，新增独立 `create-release` 任务，自动使用中文 `RELEASE_NOTES.md` 生成发布说明。
