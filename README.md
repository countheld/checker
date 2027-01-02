<p align="center"><img src="https://raw.githubusercontent.com/countheld/.github/main/profile/logo.svg" alt="Countheld logo: a one-eyed tape measure" width="120"></p>

# Countheld checker: what a Stellar vault says it holds, and what the chain shows

[![Built for Stellar](https://img.shields.io/badge/built%20for-Stellar-000000?logo=stellar&logoColor=white)](https://stellar.org)
[![Soroban](https://img.shields.io/badge/reads-Soroban%20vaults-7B61FF)](https://developers.stellar.org/docs/build/smart-contracts/overview)
[![CI](https://github.com/countheld/checker/actions/workflows/ci.yml/badge.svg)](https://github.com/countheld/checker/actions/workflows/ci.yml)
![Network](https://img.shields.io/badge/network-Stellar%20mainnet%2C%20read%20only-blue)
![Status](https://img.shields.io/badge/status-early%2C%20not%20audited-orange)
[![Licence](https://img.shields.io/badge/licence-MIT-lightgrey)](LICENSE)

**Built for Stellar.** **[See the live page](https://countheld.github.io/site/)** · **Documentation:** [Why it exists](PRD.md) · [Run it](#run-it) · [What it shows](#what-it-shows) · [Who can change it](#who-can-change-it) · [Limits](#what-it-cannot-see) · [How it works](ARCHITECTURE.md) · [Second check](docs/second-check.md) · [Roadmap](ROADMAP.md) · [Contribute](CONTRIBUTING.md) · [Security](SECURITY.md)

Shows what a Stellar vault says it holds next to what the chain shows.

People put money in a vault and a manager invests it. The vault then shows a total. This program reads that total,
then goes and looks for the money. It also says [who can stop, move or change it](#who-can-change-it) without asking
the people who put it in.

## Who it is for

- **People about to put money in a Stellar vault**, who want to know if the money can be seen.
- **Wallets and apps that offer vaults to their users**, who have to check them first.
- **Sites and researchers that publish vault totals.**

## What it shows

A made-up vault:

```text
Example Vault, by Example Labs
  Token              USDC, issued by GA5ZSEJY...
  Claimed                1,000,000.00 USDC
  In the contract          100,000.00
  In linked wallets        250,000.00
  In other contracts       150,000.00
  Not shown                500,000.00 at most, before the tokens below
    also seen              400,000.00 ABC, no price
  Operator can set         900,000.00
    last set         25 Dec 2026, up 5,000.00
  Without asking depositors:
    Stop withdrawals 1 signature, the account's only key: GAAA...
      Pausing the vault stops deposits and withdrawals.
    Replace the code 2 signatures, of 3 keys: GBBB...
  Ledger             66200451, 26 Dec 2026 14:01 UTC
```

- **Token** is which token is counted, and who issued it. Any token can call itself USDC.
- **Claimed** is the total the vault's own contract reports.
- **In the contract** is the vault's money that sits in its own contracts.
- **In linked wallets** is the vault's money in wallets that the contract itself names. We never guess who owns a wallet.
- **In other contracts** is money that another contract, such as a lending pool, holds for the vault or its linked
  wallets by its own books. We believe a pool only if it runs the real pool code.
- **Borrowed** is what those wallets owe [Blend](https://www.blend.capital) lending pools in the vault's own asset.
  Borrowed money has to be paid back, so it is taken off what was seen. The line appears only when there is a loan.
- **Not shown** is the rest. It may be invested somewhere this program cannot see. It does not mean the money is gone.
- A vault can be given new code. If it no longer runs the code its registry entry was written against, the report says
  so: the reading may then miss something.
- **Archived** means the rent for storing the vault's contract ran out and the network put it away. Its numbers can
  still be read. Using it takes restoring it first, so nothing has used it since. It does not mean money is lost.
- **Also seen** is other tokens in those wallets, or put into the pools by them. Where
  [RedStone's price contract](https://stellar.expert/explorer/public/contract/CBMGLKUQZVSAIL5CPDDAWSUY7MAKXISHMOZEVLMBUWBMFGHRJSR4WYRF)
  has a price no more than a day old, it says what they come to in the vault's asset, and at what price. **Priced ones**
  adds those up, less any that are borrowed. It is no part of what was seen and changes no other number: it is someone
  else's figure for what a token is worth.
- **Also borrowed** is other tokens those wallets owe the pools, shown the same way.

Vaults that lend also show what is still owed to them.

Some totals rest on a number the vault's operator can set, rather than one a contract works out. It is shown as
**Operator can set**, with when it was last set:

- For Upshift's vaults it is the amount counted as sent out. Moving money to or from linked wallets changes it too.
  **Last set** is the newest time the operator set it, and how far that moved it.
- For Untangled's vault it is the whole total.

A public server keeps only a few days of history. When the number was not set in that time, it says **not set since**
a date. When a vault runs code we have not read, it says the date is not known.

## Who can change it

The Stellar Development Foundation's
[security standards for DeFi](https://stellar.org/blog/ecosystem/stellar-defi-security-standards-and-best-practices)
ask that users can see the privileged powers over a protocol, and who holds them, without reading its code. Countheld
does this for the powers that bear on a depositor's money, not for every role a contract has. For each vault the report
says, where its code gives the power:

- whether anyone can **stop withdrawals**, and whether they are stopped now;
- who can **send the money out**;
- who can **set the total** the vault reports, or choose who sets it;
- who can **change the fee** taken from earnings, what it is now and how high it can go;
- who can **replace the code**, which can change everything else.

Who that is, and how many signatures the account needs, are read from the network each time. What each function does
was read once, from one version of each kind of contract, and for any other version the report says **not known**. A
power nobody holds is shown as **nobody**. Where that is the maker's word, the report says so.

A power is not a sign that anyone will use it, or has. One signature may stand for several people behind it, such as a
custodian, which the network cannot show.

A DeFindex vault's money is with strategy contracts of their own. The rows are about the vault, and a line under them
says that the strategies' keys are not shown. Where a strategy's settings name Upshift, it also says that money put
there is under that Upshift vault's admin and operator.

## Run it

You need [Go](https://go.dev/dl/). It is free to run, and it needs no account, no wallet and no keys.

```sh
go run github.com/countheld/checker@latest                # every vault in the registry
go run github.com/countheld/checker@latest sentora-usdc   # only the ones you name
go run github.com/countheld/checker@latest -json -out vaults.json   # a file for other programs
```

The vaults come from the [registry](https://github.com/countheld/registry). To use another Stellar RPC server, add
`-rpc https://...`.

## How it keeps the numbers fair

- All the amounts for a vault were true at the same moment, so a deposit halfway through cannot make them look wrong.
  What a wallet holds in other tokens and in lending pools, which seldom moves, is read before and after that moment
  and has to match.
- If something cannot be read, the vault shows "Could not read" and the reason. It never shows a zero instead.
- A wallet that is listed twice is counted once.
- Every vault was [checked a second time](docs/second-check.md) with other software and another server.
- Amounts are cut to two decimals and never rounded up. `-json` keeps every digit.

## What it cannot see

- Money on other chains, in banks, or in contracts that the vault's own contract does not name.
- Whether the server it asks is telling the truth. Every answer comes from one Stellar RPC server. `-rpc` names
  another, to compare.
- Money in a kind of contract it does not know yet. That stays under "not shown".
- A DeFindex vault that takes more than one token. It is reported as not read.
- Whether money seen in a lending pool can be taken out today. A pool lends it on to borrowers, so what is read is the
  pool's record of what it owes, and it can be paid out only while enough is not borrowed.
- The XLM an account must keep for itself. For XLM vaults, a wallet's balance includes that small reserve.
- Loans and deposits of linked wallets outside three Blend V2 pools (Fixed, Fixed v2.1 and YieldBlox). A wallet that
  borrowed anywhere else looks as if it owes nothing.
- Who else holds a part of a strategy that several share. A vault gets its own part only, as far as the strategy's
  own books agree. When the pool has less than the strategy records it owes all of them, that part is cut in the same
  proportion.
- Money in DeFa's treasury account. Its pools name one, but do not record lent money as kept there.
- What a token without a published price is worth. Where there is one, it is what the fund or issuer says it is
  worth, carried by RedStone, not what it would sell for.
- Tokens in a linked wallet that the registry does not name yet. One that arrived in the days the server still keeps
  events (about a week) is pointed out, so that it can be added. An older one is not.
- Whether a named wallet belongs to the manager. The vault's contract lets its admin name any address. A contract named
  this way is not counted, but an account is, so look at a wallet's history before you rely on it.
- A wallet that two vaults both name. Each counts it.
- Who holds an account's keys, or how they are kept. The network shows only how many signatures it asks for.
- Powers outside the vault's own contract: those of a lending pool, a strategy or a token. The issuer of USDC, for one,
  can freeze a holder's USDC.

## Licence

[MIT](LICENSE)
