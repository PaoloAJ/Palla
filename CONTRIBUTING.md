# Contributing

Bug reports and pull requests are welcome. For anything bigger than a small fix, open an issue first so we can agree on the approach.

Found a security problem? Don't open a public issue. [Report it privately on GitHub](https://github.com/PaoloAJ/Palla/security/advisories/new), or write to the contact address at the bottom of [palla.anilov.dev](https://palla.anilov.dev).

## Set up

Follow [Try it on your computer](README.md#try-it-on-your-computer). [docs/architecture.md](docs/architecture.md) explains how Palla is built and why.

- Open the app at `http://localhost:5173`. The server refuses changes from any other address.
- After pulling, run `npm install` in `web/` if the dependencies changed.

## Where things are

```
cmd/palla/     the program: serve, media rebuild
internal/      server code; the landing page and client galleries are in clientpage
db/            migrations and SQL queries
web/src/       the photographer's app, with the client gallery's script in client/
               and the landing page's styles, script and photos in landing/
deploy/        systemd units and example settings for a server
scripts/       server setup, deploy, backup, and their tests
docs/          architecture, self-hosting
```

## Before you open a pull request

- Run `make test`. Go tests that need a database use `palla_test`; each one runs in a transaction that is rolled back. `TEST_DATABASE_URL` points them somewhere else.
- Run `npm run build` in `web/` if you changed the web app. One Go test, `TestServeLifecycle`, is skipped until you have.
- Run `make sqlc` after changing `db/queries` or `db/migrations`, and commit what it writes. It needs [sqlc](https://sqlc.dev) 1.31.1.
- Only add to the database in a migration. Drop or rename a column in a later release, once no code uses it, so that going back one version still works.
- Update `docs/architecture.md` if you change how something works.
- Never commit `.env.local` or anything else with secrets in it.

Branch off `main`. Commit messages are lowercase and start with a type, such as `(fix): handle an empty gallery`. The types are `feat`, `fix`, `docs`, `refactor`, `test` and `chore`.

Four checks have to pass before a merge:

- **Web tests and build:** Vitest, TypeScript, the Vite build, and a size limit on what client pages load
- **Go tests and build:** gofmt, `go mod tidy`, `go vet`, tests on PostgreSQL 17, and Linux builds
- **Generated queries up to date:** `sqlc diff`
- **Server scripts:** `make test-scripts`

## License

Contributions are shared under the project's license, the [GNU AGPL, version 3](LICENSE).
