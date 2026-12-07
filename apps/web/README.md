# 系统工作台

现有工作台提供登录、首次改密、导航和已接入的用户、角色、组织、菜单展示管理及审计查询。功能边界与启动参数见[底座说明](../../README.md)和各系统模块的文档。工作台使用 Keel 品牌、请求协议及公共会话包。

```sh
pnpm install --frozen-lockfile
pnpm dev
pnpm lint
pnpm test
pnpm build
```

前端使用 React、TypeScript、Vite、Tailwind CSS；`pnpm build` 包含 TypeScript 检查。系统真实接口联调需要单独的一次性测试数据库，默认测试不会连接数据库。

初始脚手架来自 [ShadcnStore Vite 模板](https://github.com/shadcnstore/shadcn-dashboard-landing-template/tree/866423741fa4b62d5e9427603cb2174aedf00f80/vite-version)，采用的上游提交为 `866423741fa4b62d5e9427603cb2174aedf00f80`，原 MIT 许可保存在 [LICENSE](LICENSE)，并保留 pnpm 锁文件。

业务项目通过 StandardApp 注入 BusinessRoutes，版本制品生成、私有 Git 分发、独立消费示例见[前端发行与兼容矩阵](../../docs/architecture/前端发行与兼容矩阵.md)。
