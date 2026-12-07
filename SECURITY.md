# Security policy

## Supported versions

Keel is preparing its first public pre-release. Security maintenance will
focus on the latest published version of the Standard edition. Pre-releases
are intended for development and evaluation. Supported stable series will
be recorded here when they are released.

## Reporting a vulnerability

Use [GitHub private vulnerability reporting](https://github.com/nexxus-io/keel/security/advisories/new)
to send a report to the maintainers. This includes authentication bypass,
authorization or data-scope failures, session theft, sensitive data exposure
and unsafe migrations.

If private reporting is unavailable, open an issue requesting a private
contact channel. Keep vulnerability details out of the public issue.

Please include:

- The affected Keel component and version or commit.
- Reproduction steps using a disposable environment and sanitized data.
- Expected and observed behavior, affected routes or configuration, and impact.
- Any proposed fix or mitigation, if available.

Remove credentials, tokens, personal information and real customer data
from the report. Coordinate disclosure with the maintainers. Maintainers
will triage the report, investigate the affected versions, and coordinate a
fix and advisory when appropriate.

## Deployment security

Use unique administrator credentials and private JWT signing keys. Use HTTPS
for production browser sessions, restrict KEEL_DEV_HTTP to loopback for
development, and protect database and Nacos credentials. Nacos uses HTTPS by default; HTTP is an explicit development choice. Follow the
published migration and compatibility guidance and validate permission
boundaries in consuming business modules.

## 中文说明

请通过 GitHub 私有漏洞报告提交安全问题；如果该入口尚未启用，请公开 Issue
仅请求私密联系渠道。提供受影响版本、复现步骤和影响说明，使用隔离环境与脱敏数据。
请与维护者协调披露时间。生产部署使用独立密钥、唯一管理员密码和 HTTPS。
