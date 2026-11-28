# GoProxy

一个 HTTP/HTTPS 反向代理服务，支持配置上游代理、按请求选择代理与 TLS SNI 模式，并改写 HTML/CSS 中指向同域的链接。

## 配置

启动前设置以下环境变量：

| 环境变量 | 必需 | 说明 |
| --- | --- | --- |
| `PROXY_URL` | 是 | 上游代理地址，支持 `http`、`https`、`socks5`，例如 `http://127.0.0.1:7890`。 |
| `HTML_BASE_URL` | 是 | 对外访问本服务的基础地址，用于生成改写后的链接，例如 `http://127.0.0.1:8080`。 |
| `PORT` | 否 | 服务监听端口，默认 `8080`。 |
| `LOG_LEVEL` | 否 | 日志级别：`DEBUG`、`INFO` 或 `ERROR`，默认 `INFO`。 |
| `SNI_CHECK` | 否 | 是否校验显式 SNI 模式路由的目标证书，默认 `true`。设为 `false` 时跳过这些路由的证书校验；不影响普通代理路由的证书校验。 |

## 路由

目标 URL 可以包含端口，例如 `https://example.com:8443/path`。

| 路径格式 | 代理方式 | TLS SNI |
| --- | --- | --- |
| `/<目标 URL>` | 使用配置的上游代理 | 目标主机名 |
| `/PROXY/<目标 URL>` | 使用配置的上游代理 | 目标主机名 |
| `/NOSNI/<目标 URL>` | 直连 | 不发送 SNI |
| `/SNI/<域名>/<目标 URL>` | 直连 | 使用指定域名 |
| `/PROXY/NOSNI/<目标 URL>` | 使用配置的上游代理 | 不发送 SNI |
| `/PROXY/SNI/<域名>/<目标 URL>` | 使用配置的上游代理 | 使用指定域名 |

示例：

```text
/https://example.com:8443/page
/PROXY/NOSNI/https://example.com:8443/page
/SNI/cdn.example.com/https://example.com:8443/page
```

改写 HTML/CSS 中的同域链接时，会保留当前路由前缀，使后续请求继续使用相同的代理与 SNI 模式。
