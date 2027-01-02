# How the checker works

For people changing the code. What the numbers mean is in the [README](README.md).

## The parts

```text
registry (another repository)     which vaults, and how to read each
        |
      main.go                     one vault at a time, text or JSON
        |
  internal/reader                 what each kind of vault says about itself
        |                  \
  internal/chain            internal/report
  reads a Stellar RPC       the amounts, and how they are written
  server, never writes
```

`internal/fakerpc` is a stand-in RPC server, so the tests need no internet.

## One vault, step by step

`reader.Read` gives a whole report or an error, never half a report.

1. **Find.** The reader for this kind of vault asks the contract which token it takes, and which wallets and other
   contracts it names.
2. **Describe.** Each token is asked for its name and its decimals.
3. **First look at Blend.** Each linked wallet is looked up in three pools, to learn which tokens need a rate.
4. **One moment.** The claim and the amounts are read together until they are all true at once: either every answer
   comes from the same ledger, or two full rounds in a row give the same answers. After eight rounds it gives up.
   A lending pool's rates grow with every ledger, so where there is one only the first way works, and a round has to
   fit between two ledgers at one request every 250 ms. What the wallets have in the pools, and the other tokens they
   hold, are therefore read before and after, not among the rest, and must not have changed.
5. **History.** If part of the claim can be set by an operator, when that last happened is looked up, no later than the
   ledger of step 4.
6. **Prices.** RedStone's price contract is asked about the other tokens. Its figures go beside the holdings and into
   no amount. A price over a day old is no price. It is the feed's latest when asked and carries its own time, and if
   the feed cannot be read the report says so and keeps its amounts.
7. **New tokens.** The server is asked for every `transfer` and `mint` to a linked wallet that it still keeps. A token
   that nothing names is put in the report as `unlisted`, for someone to look at. It is not an amount and counts for
   nothing.
8. **Who can change it.** If the vault runs code whose powers were read, the accounts it names are looked up, and how
   many signatures each needs. This is no amount, so it need not be of the moment of step 4. What a treasury has
   approved a vault to pay out is an amount, and is read in step 4.
9. **Finish.** `report.Finish` works out what is not shown:
   claim - in the contract - in wallets - in other contracts + borrowed, never below zero or above the claim.
10. **Is it current?** The command refuses a report whose ledger closed more than 10 minutes ago: a server that has
    fallen behind answers all the same.

## The kinds of vault

| Reader | The claim | Where it looks |
|---|---|---|
| `upshift` | `total_assets` | the vault, and the wallets from `get_subaccounts` |
| `untangled` | `total_assets` | the vault, and the `Treasury` it keeps |
| `defa` | `get_active_tvl` | the counting contract and the pools it allows; it also adds up the loans |
| `defindex` | `fetch_total_managed_funds` | the vault, its strategies, and the Blend pools they lend through |

A strategy that does not lend through a pool we can check is put in `not_followed`, with what the vault says it holds.

A new kind is one file in `internal/reader` that returns a `found`, and one line in `finders`. The registry must know
the name too. A `found` can also carry `places` (other contracts that hold money), `loans`, `byHand` (the part an
operator can set) and `powers`.

## What is believed, and why

Anyone can deploy a contract that says anything, so some answers are believed only from code that has been read.

- **The vault's own code** is compared with the hash in its registry entry. A difference does not stop the reading,
  but the report says so.
- **A lending pool** is believed only if it runs the Blend V2 pool code, told by its hash. The factory is not asked,
  because a newer factory makes pools with the same code that the older one does not know.
- **A date for an operator's setting** comes from events, and only for two versions of Upshift's code, told by hash.
  For any other version the date is left out.
- **A wallet** counts only if the vault's own contract names it and it is an account. A named contract is left out.
- **A vault's part of a strategy** is the smaller of what the vault says and what the strategy says.
- **What a function lets someone do** is said only for the versions of code listed in `internal/reader/powers.go`.
  Before adding one, ask the network to simulate each call and see whose signature it wants, as in
  [the second check](docs/second-check.md#who-can-change-it).
- **Archived** means the vault's own contract is paid up to a ledger that has passed. Its numbers can still be read.
- **A token's symbol** is what it calls itself. One that is empty, very long or not printable fails the read.
- **An issuer** holds none of its own token, though the token's contract says it holds the largest number there is.

A vault's own claim is not believed or doubted. It is the thing being compared.

## Limits that come from the server

- The public server refuses bursts, so requests are 250 ms apart. A refusal, a dropped connection or a short outage is waited out and the request sent again, up to five times.
- One request can ask about 200 contracts at most. A vault with more pools than that cannot be read yet.
- Events are kept for some days only. Older than that, the report says "not set since" a date.
- Each vault has two minutes.

## Rules that should not break

- Read only: no keys, no signing, no sending.
- A failed read is an error, never a zero.
- All amounts in a report are true at the same moment.
- Amounts are whole numbers in the token's smallest unit. No floating point.
- What is owed is rounded up. What is held is rounded down.
