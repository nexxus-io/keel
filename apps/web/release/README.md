# Keel Web · Standard

Apache-2.0 TypeScript/React 工作台制品。通过标准入口、业务路由映射与公共组件子路径集成。包内使用同一份浏览器会话；业务代码从本包 auth/session 子路径取用。

消费方需要 React、ReactDOM、Tailwind CSS 和支持 TSX 的 Vite 工程，并导入本包 styles.css。保持同源 /api 代理和服务端权限检查。仅使用 package.json exports 中的公开入口。
