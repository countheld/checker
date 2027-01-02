<p align="center"><img src="https://raw.githubusercontent.com/countheld/.github/main/profile/logo.svg" alt="Countheld logo: a one-eyed tape measure" width="120"></p>

# Countheld checker: what a Stellar vault says it holds, and what the chain shows

[![Built for Stellar](https://img.shields.io/badge/built%20for-Stellar-000000?logo=stellar&logoColor=white)](https://stellar.org)
[![Soroban](https://img.shields.io/badge/reads-Soroban%20vaults-7B61FF)](https://developers.stellar.org/docs/build/smart-contracts/overview)
[![CI](https://github.com/countheld/checker/actions/workflows/ci.yml/badge.svg)](https://github.com/countheld/checker/actions/workflows/ci.yml)
![Network](https://img.shields.io/badge/network-Stellar%20mainnet%2C%20read%20only-blue)
![Status](https://img.shields.io/badge/status-early%2C%20not%20audited-orange)
[![Licence](https://img.shields.io/badge/licence-MIT-lightgrey)](LICENSE)

**Built for Stellar.** **[See the live page](https://countheld.github.io/site/)** · **Documentation:** [Why this exists](#why-this-exists) · [What it is and isn't](#what-it-is-and-what-it-isnt) · [What it shows](#what-it-shows) · [What is covered](#what-is-covered) · [Who can change it](#who-can-change-it) · [Run it](#run-it) · [Limits](#what-it-cannot-see) · [How it works](ARCHITECTURE.md) · [Check the method](docs/method.md) · [Second check](docs/second-check.md) · [Roadmap](ROADMAP.md) · [Contribute](CONTRIBUTING.md) · [Security](SECURITY.md)

**Before you trust a vault's numbers, see what the chain can account for.**

Countheld reads what a Stellar vault says it holds, looks for that money on chain, and shows how much it can see, how
much it cannot, and where each number comes from. It also says
[who can stop, move or change it](#who-can-change-it) without asking the people who put it in.

## Why this exists

People put money in a vault, a manager invests it, and the vault shows a total. Sometimes the vault's contract works
that total out itself. Sometimes a person types in all or part of it. From the outside the two look the same.

This is not a guess about how vaults might work. The published audit of one Stellar vault contract records it as a
finding: [part of the total is reported by an operator, with no way to check it on
chain](https://github.com/upshift-protocol/stellar-upshift-vault-contracts/blob/bb04f5341a16f65d3f5f546e7e3b8715ce57664e/docs/AUDIT.md),
partly solved, with the remaining risk accepted.

The Stellar Development Foundation's
[security standards for DeFi](https://stellar.org/blog/ecosystem/stellar-defi-security-standards-and-best-practices)
also ask that users can see the privileged powers over a protocol without reading its code.

Countheld answers both for an ordinary person: how much of this money can be seen, and who can change that. The longer
version, with who it is for and what it will not do, is in [PRD.md](PRD.md).

## What makes it different

A block explorer shows one contract or account at a time, and a vault's total is whatever the vault says. Countheld
puts the two side by side:

- **It starts from the claim and goes looking for the money**, across the vault, the wallets its contract names and the
  lending pools it can check.
- **It does not take every contract's word.** A lending pool is believed only if it runs the Blend V2 pool code.
- **A failed read is never a zero.** A test breaks each server answer in turn: the report fails or stays the same.
- **It shows who has power over the money**, with how many signatures each account needs today.
- **The [list of vaults](https://github.com/countheld/registry) links to its sources**, so you can open them and disagree.
- **It gives no score or rating.** It shows the figures and what they rest on.

## What it is, and what it isn't

It is a way to see, on Stellar mainnet, how much of what a vault reports can be found. It only reads.

It is **not**:

- proof that a vault is solvent, or proof of its reserves: it does not know everything a vault owes or holds elsewhere;
- a security audit of any contract;
- a promise that money put in a vault is safe, or a forecast that a vault will fail;
- financial advice.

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

The main figures, all in the token the vault takes in:

| Line | What it means |
|---|---|
| **Claimed** | The total the vault's own contract reports. |
| **In the contract** | The token held by the vault's own contracts. |
| **In linked wallets** | The token held by wallets that the vault's contract names. We never guess who owns a wallet. |
| **In other contracts** | What another contract, such as a lending pool, holds for the vault or those wallets by its own books. |
| **Not shown** | The claim less what was seen, with any borrowing added back. |

**"Not shown" does not mean the money is gone.** It may be invested somewhere this program cannot follow.

The other lines:

- **Token** is which token is counted, and who issued it. Any token can call itself USDC.
- **Borrowed** is what those wallets owe [Blend](https://www.blend.capital) lending pools in the vault's own asset.
  Borrowed money has to be paid back, so it is taken off what was seen. The line appears only when there is a loan.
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

## What is covered

There are four readers, one for each kind of vault. This is not every vault on Stellar. The vaults listed on 2 January
2027:

| Kind of vault | Listed | Where it looks | What stays under "not shown" |
|---|---|---|---|
| Upshift | earnUSDC, earnXLM, Sentora USDC | the vault, its linked wallets and their deposits in three Blend pools | money in strategy contracts, which are not followed yet, and money invested elsewhere |
| DeFindex, with one token | Meru Earn USDC, Meru USDC, Beans USDC, Beans EURC, Soroswap Earn USDC, TroqPay Everyday, Vaquita USDC | the vault and the strategies that lend through a Blend V2 pool | money in any other kind of strategy |
| Untangled | USDyc | the vault and its treasury wallet | what the treasury has invested elsewhere |
| DeFa | DeFa invoice pools | the counting contract and its pools | money lent out to borrowers |

### How strong each figure is

Seeing money is not all the same strength of evidence:

| Figure | Read from | What you are trusting |
|---|---|---|
| The claimed total | the vault's own contract | the vault. Where a person can type in part of it, the report says how much |
| In the contract, in linked wallets | the token's balance for that address | the token's contract |
| In other contracts: a wallet's deposit in a lending pool | the pool's record of what it owes | the pool's books. Only a pool running Blend V2's code is believed |
| In other contracts: a DeFindex vault's part of a strategy | the pool's record, and what the vault and the strategy record about each other | the books of the pool, the strategy and the vault. Where the last two differ, the smaller figure counts |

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

The parts of an answer do not all come from the same place:

| Part of the answer | Where it comes from |
|---|---|
| Which account holds a power, how many signatures it needs, the fee now, whether withdrawals are stopped | read from the network each time |
| What a function lets its caller do | read once, for the versions of code listed in the checker; for any other the report says **not known** |
| "Nobody", where the maker has published that no account can | the maker's word, and the report says so |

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
- A server that has fallen behind the network still answers, with figures that were true once. A reading from a ledger
  that closed more than 10 minutes ago is not shown; the vault is "Could not read", with that reason.
- A wallet that is listed twice is counted once.
- Every listed vault has been [read a second time](docs/second-check.md) with other software and another server, by a
  [script you can run yourself](scripts/second-check.py).
- Amounts are cut to two decimals and never rounded up. `-json` keeps every digit.

## What it cannot see

- Money on other chains, in banks, or in contracts that the vault's own contract does not name.
- Whether the server it asks is telling the truth. Every answer comes from one Stellar RPC server. `-rpc` names
  another, to compare.
- Money in a kind of contract it does not know yet. That stays under "not shown". Where a DeFindex vault says which
  strategy holds it, the report names the strategy and the amount as not checked (`not_followed` in the JSON), so that
  it can be told from money that was looked for and not seen.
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
- Debts a linked wallet has in other tokens are listed, not taken off. Money that backs such a loan is still counted
  as seen.
- Which place a shortfall is in. The figures are compared as totals, so money found in one place makes up for money
  not found in another. [How each figure is worked out](docs/method.md), for someone who knows these vaults.
- Who holds an account's keys, or how they are kept. The network shows only how many signatures it asks for.
- Powers outside the vault's own contract: those of a lending pool, a strategy or a token. The issuer of USDC, for one,
  can freeze a holder's USDC.

## The three parts

| Repository | What it does |
|---|---|
| [registry](https://github.com/countheld/registry) | says which vaults to read, and where each one's total comes from, with links |
| **checker** (this one) | reads each vault and works out what can be seen |
| [site](https://github.com/countheld/site) | publishes the results once a day as a [web page](https://countheld.github.io/site/) anyone can read |

## Licence

[MIT](LICENSE)
