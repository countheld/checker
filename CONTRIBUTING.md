# Contributing

Thanks for helping.

## What you need

- Go, at the version in [`go.mod`](go.mod) or newer

## Where things are

[ARCHITECTURE.md](ARCHITECTURE.md) explains how the parts fit together. Read it first.

- `internal/chain` reads contracts on Stellar.
- `internal/reader` knows how each kind of vault keeps its numbers. There is one file for each kind.
- `internal/report` holds the result and prints it.
- `internal/fakerpc` is a stand-in for Stellar, so the tests need no internet.

## Add a kind of vault

1. Add a file in `internal/reader` with one function. It says which token the vault takes, which function gives its
   total, and which contracts and wallets the vault's own contract names.
2. Add it to `finders` in `reader.go`.
3. Add tests with the fake chain, including one where a read fails.
4. Run it on the real vault and compare it with numbers you looked up another way.

To add a vault of a kind we already read, send it to the [registry](https://github.com/countheld/registry) instead.

## Sending a change

- Run `gofmt -l .`, `go vet ./...` and `go test ./...` first.
- Keep a pull request to one thing.
- Update [ROADMAP.md](ROADMAP.md) in the same pull request. If your change touches no item, put
  `Roadmap: none - <reason>` on a line of its own in a commit message. CI checks this.
- A bug fix comes with a test that fails without the fix.
- Say how you checked it, and say what you could not check.

## Things we're strict about

- **Read only.** The checker never signs, never sends and never asks for a key.
- **A failed read is an error, never a zero.**
- **Facts only.** Say "not shown". We do not accuse anyone, and we give no scores.
- **No guesses.** A wallet counts only if the vault's own contract names it.

## Security problems

See [SECURITY.md](SECURITY.md).
