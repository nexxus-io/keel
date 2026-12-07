# PostgreSQL initialization

Prepare a dedicated empty database, run the project's system migration command, then explicitly create the administrator using the bootstrap command.

For the Keel demonstration application:

```sh
go run ./cmd/keel migrate-system
go run ./cmd/keel bootstrap-identity
```

Provide a unique initial password via standard input (end with EOF). Prefer piping a password from your private password manager or a protected file, so it is not exposed through shell history or terminal echo. The bootstrap command requires an empty identity account table and creates the admin account with forced password change. Store the password securely and change it at first login.
