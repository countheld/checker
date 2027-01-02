# What Countheld is for

This covers all three parts: this checker, the [registry](https://github.com/countheld/registry) and the
[live page](https://countheld.github.io/site/). How they fit together is in [ARCHITECTURE.md](ARCHITECTURE.md), and what
is done and left in [ROADMAP.md](ROADMAP.md).

## The problem

A vault on Stellar takes people's money, a manager invests it, and the vault shows a total. Sometimes the vault's
contract works that total out itself. Sometimes a person types in all or part of it. From the outside the two look the
same.

The person about to put money in also cannot easily tell who could stop them taking it out, send it elsewhere, or
change the rules, without reading the contract's code.

## Who it is for

1. **Someone about to put money in a Stellar vault**, or who already has. They open a web page. No account, no wallet.
2. **A wallet or app that offers vaults to its users** and has to check them first. It reads the same numbers as a file.
3. **A site or researcher that publishes vault totals** and wants to know how much of a total can be seen.

## What it does

For each vault in the list:

- reads the total the vault reports;
- looks for that money: in the vault's own contract, in wallets the contract names, and in other contracts whose own
  books say they hold it;
- says what is left over as **not shown**;
- says who can stop withdrawals, send the money out, set the total, change the fee or replace the code, and how many
  signatures that takes;
- keeps each day's reading.

## What it will not do

- **Judge a vault.** No scores, ratings or warning colours. "Not shown" does not mean the money is gone.
- **Touch money.** It never asks for a key, signs or sends.
- **Guess.** A wallet counts only if the vault's own contract names it. What a function does is said only for a version
  of the code that was read.
- **Hide what it could not read.** A failed read is shown as a failed read, never as zero.
- **Follow money off Stellar.** Banks and other networks stay under "not shown".

## Why it matters

The Stellar Development Foundation's
[security standards for DeFi](https://stellar.org/blog/ecosystem/stellar-defi-security-standards-and-best-practices)
say users should be able to see the powers that exist over a protocol without reading its code or taking someone's word.
Countheld does this for the powers that bear on a depositor's money. It is not a full list of every role a contract has.

Checking a vault's total is work people do by hand. In February 2026 a reviewer at a public listing site
[asked a project for access to its app to verify the numbers](https://github.com/DefiLlama/DefiLlama-Adapters/pull/18038#issuecomment-3950292817).
That shows the job exists. It was not a request for this tool.

## What counts as working

- Every listed vault is read every day, and a vault that cannot be read says so.
- A number on the page can be reproduced by someone else. The first readings were [checked again](docs/second-check.md)
  with other software and another server.
- A change in who can move a vault's money, or in the code it runs, is noticed by the next daily run.

## Limits

The [list of what it cannot see](README.md#what-it-cannot-see) is part of the product. It is early and has not been
audited.
