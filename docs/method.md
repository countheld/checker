# How each figure is worked out, and how it could be wrong

For someone who knows one of these vaults and wants to check the method. Nobody outside the project has done that yet.
If something here is wrong, [open an issue](https://github.com/countheld/checker/issues).

## The one sum

```text
not shown = claimed - in the contract - in linked wallets - in other contracts + borrowed by linked wallets
```

It is never below zero or above the claim. It is a sum of totals: money found in one place makes up for money not
found in another, so read the places as well as the result.

## What is asked, by kind of vault

A balance is always the token contract's `balance` for that address. A linked wallet is an account that the vault's
own contract names; a contract named that way is not counted.

### Upshift

| Figure | Asked |
|---|---|
| Claimed | the vault's `total_assets`. In the [published code](https://github.com/upshift-protocol/stellar-upshift-vault-contracts/blob/33a02f4d17de27d899ca5686e5bb77250222c501/contracts/august-vault/src/contract.rs) it is the vault's balance, plus what its strategy contracts report, plus the operator's amount |
| The part an operator sets | the vault's `get_deployed_assets` |
| Token | the vault's `query_asset` |
| In the contract | the balance of the vault |
| Linked wallets | the balances of the accounts in `get_subaccounts`, and their positions in three Blend pools |

Strategy contracts are not read, so anything in one stays under "not shown". For the three listed vaults they held
nothing on 2 January 2027: the claim less the vault's balance and the operator's amount was zero to the last unit.

### Untangled

| Figure | Asked |
|---|---|
| Claimed | the vault's `total_assets`, which it keeps as one stored number |
| Token | `AssetAddress` in the vault's storage |
| In the contract | the balance of the vault |
| Linked wallets | the balance of `Treasury` in the vault's storage, and its positions in three Blend pools |

### DeFindex, with one token

| Figure | Asked |
|---|---|
| Claimed, token and strategies | the vault's `fetch_total_managed_funds` |
| In the contract | the balance of the vault |
| In other contracts | for each strategy that names a Blend V2 pool, the vault's part as below |

A strategy's pool is `Config.pool` in its storage, and what it owes all its vaults together is `Reserves.total_b_tokens`.
The vault's part is the smaller of what the vault says is there and the strategy's `balance` for the vault. If the
pool's `get_positions` for the strategy holds fewer units than the strategy owes, every part is cut in the same
proportion. It is never more than those units are worth at the pool's `b_rate`. A pool is believed only if it runs the
Blend V2 pool code. Any other strategy is reported as not checked.

In the [published code](https://github.com/paltalabs/defindex/blob/a0fcabfae38f1c7b0c9c2f10ff51d225f8edc2f1/apps/contracts/vault/src/funds.rs)
the total leaves out fees already set aside for the managers. Their share of gains not yet reported is still in it.

### DeFa

| Figure | Asked |
|---|---|
| Claimed | the counting contract's `get_active_tvl` |
| In the contract | the balances of the counting contract and of the pools it lists as `AllowedPool` |
| Loans, shown beside and counted in no figure | each pool's `PrincipleToRepay` and `PoolEndTime` |

### A linked wallet's Blend positions

Fixed, Fixed v2.1 and YieldBlox are asked with `get_positions`. What the wallet has supplied, as collateral or not, is
counted at `b_rate` and rounded down. What it owes in the vault's token is added back at `d_rate` and rounded up.

## How "can be seen" could be too high

- **A linked wallet's money may not be the vault's.** Its whole balance of the token counts.
- **Debts in other tokens are not taken off.** A deposit that backs a loan in another token is counted in full. The
  report lists such debts beside the figures.
- **Debts outside the three Blend pools are not seen at all.**
- **A pool's books are taken as right**, and what it has lent out may not be available to withdraw.
- **One server answers.** The [second check](second-check.md) asked another, once.
- **Two vaults could name one wallet.** Each would count it. No two listed vaults did on 2 January 2027.

## How it could be too low

- Money in a strategy or protocol that has no reader here, on another chain or in a bank.
- Money in a contract that the vault names as a wallet, which is not counted.
- A linked wallet's deposit in any other pool.

## Questions still open

An answer to any of these, with a source, would change the method or confirm it.

1. **Untangled:** is everything in the treasury the vault's, or does the treasury hold money for others too?
2. **DeFa:** is `get_active_tvl` the principal still lent out, and `PrincipleToRepay` the right figure for what a pool
   is owed?
3. **All four:** is there a place where a vault of this kind normally keeps money that is not in the tables above?
