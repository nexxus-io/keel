# Third-party notices

Keel's original code is licensed under Apache-2.0 (see LICENSE).
Third-party material retains its own license. This notice distinguishes source
included in Keel from dependencies resolved by the consumer.

## Included material

The web workbench derives from the ShadcnStore dashboard landing template,
Vite edition, revision
`866423741fa4b62d5e9427603cb2174aedf00f80`.
Copyright (c) 2025 ShadcnStore, MIT License. The complete original license is
in [apps/web/LICENSE](apps/web/LICENSE), and is shipped as TEMPLATE-LICENSE
in the web package.

Source: https://github.com/shadcnstore/shadcn-dashboard-landing-template

The workbench also includes the unmodified Tailwind utility stylesheet from
`shadcn` npm package 4.21.4 (`dist/tailwind.css`). Copyright (c) 2023 shadcn,
MIT License. The exact license is retained alongside the stylesheet in
[apps/web/src/vendor/shadcn/LICENSE.md](apps/web/src/vendor/shadcn/LICENSE.md)
and included in the Web package. Source: https://github.com/shadcn-ui/ui.
The shadcn CLI and its dependency tree are not required by consumers.

## Dependencies

The Go modules and Web lockfile retain version constraints and integrity
metadata. Dependencies are resolved from the Go and npm repositories; they
are not vendored in these release artifacts. Distributors of compiled
applications must review the applicable notices and redistribution terms.
Some build dependencies have MPL-2.0 (lightningcss), CC-BY-4.0 (caniuse-lite),
or BlueOak-1.0.0 (isexe, minimatch) licenses.

The Valkey client dependency, valkey-go, is distributed under Apache-2.0.

The Nacos integration has an Alibaba Cloud SDK transitive dependency chain.
The exact selected archives have been reviewed for standalone license files:

| Module | Version | Evidence |
| --- | --- | --- |
| github.com/alibabacloud-go/endpoint-util | v1.1.1 | LICENSE in archive |
| github.com/alibabacloud-go/alibabacloud-gateway-pop | v0.1.8 | LICENSE in archive |
| github.com/alibabacloud-go/darabonba-string | v1.0.2 | README declares Apache-2.0; no standalone license file |
| github.com/alibabacloud-go/darabonba-array | v0.1.0 | No standalone license file or explicit grant found in archive |
| github.com/alibabacloud-go/darabonba-encode-util | v0.0.2 | No standalone license file or explicit grant found in archive |
| github.com/alibabacloud-go/darabonba-map | v0.0.2 | No standalone license file or explicit grant found in archive |

The older darabonba-signature-util dependency is no longer selected. The
remaining missing license evidence is an upstream issue; Keel does not
assert a license on behalf of upstream authors. Confirm the exact applicable
terms with upstream before redistributing compiled code containing these
modules. Keel releases its own source and module artifacts, not third-party
binary distributions or vendored copies of these libraries.
This is not a complete legal review of every target-platform dependency.
