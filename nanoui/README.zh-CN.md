# nanoui

微信小程序与它背后的后端 —— 平台对外的客户端，独立部署。

它**不在 compose 栈里**，也不持有数据库：小程序跟这个后端说话，后端再通过平台的内部 API 说话。

## 它是什么

- **小程序四个 tab。** 首页（你的智能体一眼可见）、对话（接网关的网页渠道）、
  我的（账号、绑定、偏好）、订阅。
- **微信登录。** 小程序递一个 `code`，后端拿它换平台会话，客户端从不接触平台密钥。
- **账号与绑定。** 你是谁、能跟哪些智能体说话、小程序要展示的偏好。
- **订阅。** 套餐、订单与当前档位，从平台读取。
- **自己不存东西。** 它返回的一切都属于某个拥有它的模块。

## 它在哪

| | |
|---|---|
| 部署 | 独立于 compose 栈；小程序需要一个已备案的 HTTPS 域名 |
| 集合 | 无 —— 账号、绑定、订阅的事实都来自平台 |
| 端口 | 默认 `8088` |
| 与谁对话 | `nanoauth`（微信登录、令牌校验）、`nanoportal`（智能体、偏好）、`nanogateway`（对话渠道） |

## 快速开始

```bash
cd backend
NANOUI_BACKEND_NANOAUTH_URL="https://your-platform.example.com/auth" \
  go run ./cmd/nanoui-backend
```

小程序本身在微信开发者工具里以 `miniapp/` 为项目根打开；它的请求域名必须指向这个后端的 HTTPS 地址。

## API

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/api/auth/wechat/login` | 用微信 `code` 换会话 |
| GET | `/api/miniapp/bootstrap` | 客户端启动配置 |
| GET | `/api/miniapp/account` | 调用者的账号 |
| GET | `/api/miniapp/subscription` | 当前订阅 |
| GET | `/api/miniapp/plans` | 可选套餐 |
| POST | `/api/miniapp/orders` | 创建订单 |
| GET | `/api/miniapp/bindings/current/runtime` | 当前绑定的运行时状态 |
| GET | `/api/miniapp/bindings/current/preferences` | 绑定的偏好 |
| PUT | `/api/miniapp/bindings/current/preferences` | 更新偏好 |
| GET | `/healthz` | 存活 |

## 配置

| 变量 | 含义 |
|---|---|
| `NANOUI_BACKEND_ADDR` | 监听地址，默认 `:8088` |
| `NANOUI_BACKEND_NANOAUTH_URL` | 换微信码、验令牌的地方 |
| `NANOUI_BACKEND_PORTAL_URL` | 智能体与绑定偏好在哪儿 |

## 设计决策

- **要后端，不要直连。** 小程序拿不住平台密钥，也不该被信任持有；所有调用经过这个服务，
  它持有凭据，并把微信身份映射到平台账号。
- **不建数据库。** 账号状态的第二份副本，从有人在控制台改了偏好那一刻就开始漂移；
  这个服务选择去问。
- **独立部署，同一套契约。** 小程序在 compose 之外，因为微信要求已备案的 HTTPS 域名 ——
  平台本身不需要。
- **对话页用网关的网页渠道**，所以小程序里的对话，和这个人在浏览器里看到的是同一段。

## 文档

- [`docs/WECHAT_MINI_PROGRAM_DESIGN.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/WECHAT_MINI_PROGRAM_DESIGN.md) —— 客户端、页面与登录流程
- [`docs/ACCOUNT_MANAGEMENT_DESIGN.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/ACCOUNT_MANAGEMENT_DESIGN.md) —— 账号与渠道绑定
- [`docs/README.md`](https://github.com/kobeyoung81/nanosec/blob/master/docs/README.md) —— 全部文档索引

## 状态

随 `v0.1.0` 发布；本模块的版本钉在本仓的 `versions.lock` 里。

## 贡献与安全

开发与提交规则见
[`CONTRIBUTING.md`](https://github.com/kobeyoung81/nanosec/blob/master/CONTRIBUTING.md)；
漏洞请按
[`SECURITY.md`](https://github.com/kobeyoung81/nanosec/blob/master/SECURITY.md) 私下报告，
不要开公开 issue。

## 许可证

[AGPL-3.0](./LICENSE)。名称与标志另有说明 —— 见 [`NOTICE`](./NOTICE)。
