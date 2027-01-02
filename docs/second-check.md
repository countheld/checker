# A second check of every vault

Done on 26 Dec 2026, around ledger 66200840. Every number below was read twice:

1. by this checker, from `mainnet.sorobanrpc.com`
2. by other software from another company's server: the `stellar` command line tool with `rpc.lightsail.network` for
   contracts, and Horizon for wallets

| Vault | What was compared | Checker | Second source | Same? |
|---|---|---|---|---|
| earnUSDC | Claimed | 37,208,278.589555 | 37,208,278.589555 | Yes |
| | In the contract | 1,489,735.529555 | 1,489,735.529555 | Yes |
| | In linked wallets | 1,790,239.0593526 | 1,790,239.0593526 | Yes |
| | Also seen: savUSD | 7,438,897.66 | 7,438,897.6619210 | Yes |
| | Also seen: USPC | 7,922,393.89 | 7,922,393.8909240 | Yes |
| earnXLM | Claimed | 39,862,149.5421046 | 39,862,149.5421046 | Yes |
| | In the contract | 2,068,620.0621046 | 2,068,620.0621046 | Yes |
| | In linked wallets | 13,747,669.5658729 | 13,747,669.5658729 | Yes |
| Sentora USDC | Claimed | 93,884,806.517201 | 93,884,806.517201 | Yes |
| | In the contract | 93,884,806.517201 | 93,884,806.517201 | Yes |
| | In linked wallets | 0 | 0 | Yes |
| USDyc | Claimed | 151,546.3138456 | 151,546.3138456 | Yes |
| | In the contract | 0 | 0 | Yes |
| | In linked wallets | 131,203.533825 | 131,203.533825 | Yes |
| DeFa invoice pools | Claimed | 4,014,959.86 | 4,014,959.86 | Yes |
| Meru Earn USDC | Claimed | 13,466,675.9975754 | 13,466,676.7200004 | 0.72 apart |
| Meru USDC | Claimed | 4,026,532.1944662 | 4,026,532.1944870 | 0.00002 apart |

The Meru vaults earn interest all the time and the two readings were minutes apart, so a small difference is expected.

For the two Meru vaults we also asked the lending pools directly. Each pool held at least as much for the vault's
strategy as the vault says it lent. Other vaults share the same strategies, so the pools hold more.

## What the operator can set

Added on 30 Dec 2026. The checker's numbers were compared with a reading made with Stellar's JavaScript library, from
the same server.

| Vault | What was compared | Both readings | Same? |
|---|---|---|---|
| earnUSDC | Operator can set | 35,741,638.59 | Yes |
| | Last set | 28 Dec 2026 16:33 UTC, up 23,095.53 | Yes |
| earnXLM | Operator can set | 37,799,469.45 | Yes |
| | Last set | 28 Dec 2026 16:34 UTC, up 5,939.97 | Yes |
| Sentora USDC | Operator can set | 0 | Yes |
| USDyc | Operator can set | 151,546.31 | Yes |

## Who can change it

Added on 1 Jan 2027, around ledger 66309000, in two ways.

**Whose signature.** Each call below was given to a mainnet RPC server to simulate, which runs the deployed code and
answers with the signature it asks for. Nothing was signed or sent.

| Vault | Call | Signature asked for |
|---|---|---|
| earnUSDC, earnXLM | `pause`, `upgrade`, `set_operator` | the admin, `GDYN…UDJ3` |
| earnUSDC, earnXLM | `update_deployed_assets`, `deposit_to_subaccount` | the operator, `GCDR…76UH` |
| Sentora USDC | `pause`, `upgrade`, `set_operator` | the admin, `GCE5…ZWFH` |
| Sentora USDC | `update_deployed_assets`, `deposit_to_subaccount` | the operator, `GABF…YFH2` |
| Meru Earn USDC | `upgrade` | the manager contract `CBXB…Q3TB` |
| the manager contract | `upgrade_vault`, `set_vault_manager` | `GAYB…TWPL` |
| USDyc | `set_total_assets` | `GCMV…5SAQ` |
| USDyc | `set_oracle` | the treasury, `GAFB…QSGC` |
| DeFa | `upgrade`, `set_allowed_pool`, `propose_new_admin` | `GDQO…IZJZ` |
| Meru USDC | `upgrade` | the manager contract `CBXB…Q3TB` |
| Meru USDC | `rebalance`, called by `GAYB…TWPL` | `GAYB…TWPL` |
| Meru Earn USDC | `rebalance`, called by `GCNT…NDEX` | `GCNT…NDEX` |
| the manager contract, for Meru Earn USDC | `set_fee_bounds` | `GAYB…TWPL` |
| the manager contract, for Meru Earn USDC | `lock_fees` with a new rate, called by `GAYB…TWPL` | `GAYB…TWPL` |
| the manager contract, for Meru Earn USDC | `lock_fees` with a new rate, called by `GCED…547G` | `GCED…547G` |

Also simulated: a deposit into USDyc moves the USDC to the treasury in the same transaction. A redemption, while the
treasury had approved nothing, was refused by the USDC contract with "not enough allowance to spend". The code of
USDyc's contract and of the manager contract imports none of the network's functions that replace code.

**How many signatures.** The checker reads each account from an RPC server. The same nine accounts were read from
Horizon, and all agree: `GCNT…NDEX` needs 2 of 3, the treasury `GAFB…QSGC` 2 of 4, and the other seven have one key.

**The five vaults added on 2 January 2027** run the same DeFindex code as the Meru vaults, and have an account as
their manager. For each, `upgrade` and `lock_fees` were simulated, and each asked for the account the report names:
`GC5Z…LYP` for Beans USDC, Beans EURC and Soroswap Earn USDC (2 of 3 on Horizon), `GAH6…SX7Y` for TroqPay (2 of 2)
and `GAK5…2YUB` for Vaquita (1 key). The totals the checker read for all five match `fetch_total_managed_funds` asked
with the Stellar command line tool on another RPC server, to within the interest of a few minutes. Strategy contracts
of the three kinds these vaults use have no function that replaces their code. Their other keys were not checked.

## All twelve vaults again, with separate sums

Added on 2 Jan 2027, ledgers 66318091 to 66318260. [`scripts/second-check.py`](../scripts/second-check.py) shares no
code with the checker: it reads each vault with the Stellar command line tool from `rpc.lightsail.network`, does the
sums itself, and compares them with the checker's, read from `mainnet.sorobanrpc.com` a minute or two before. It
follows the same method as the checker, so this checks the reading and the sums, not whether the method is the right
one.

| Vault | Claimed, by the checker | Not shown, by the checker | The second reading |
|---|---|---|---|
| earnUSDC | 38,111,289.2252610 USDC | 33,964,375.7706474 | the same to the last unit |
| earnXLM | 40,159,483.4456883 XLM | 23,999,058.7373157 | the same to the last unit |
| Sentora USDC | 99,509,796.5989697 USDC | 0 | the same to the last unit |
| USDyc | 151,546.3138456 USDC | 41,593.7083631 | the same to the last unit |
| DeFa invoice pools | 4,014,959.8600000 USDC | 4,014,959.8600000 | the same to the last unit |
| Beans USDC | 95,420.0492109 USDC | 0 | the same to the last unit |
| Beans EURC | 11,137.1702466 EURC | 0 | interest apart |
| Meru Earn USDC | 14,704,127.8430775 USDC | 170.5299064 | interest apart |
| Meru USDC | 2,895,260.2062390 USDC | 0 | interest apart |
| Soroswap Earn USDC | 37,888.2730304 USDC | 378.5855267 | interest apart |
| TroqPay Everyday | 9,305.9813613 USDC | 0 | interest apart |
| Vaquita USDC | 23,450.8829271 USDC | 0 | interest apart |

Compared for each: claimed, in the contract, in wallets, in other contracts, borrowed and not shown; also what the
operator can set, and what DeFa's pools are still owed. "Interest apart" means the DeFindex vault had earned between
the two readings: no figure differed by more than five parts in a hundred million.

To run it yourself, with Python 3 and the [`stellar` command line tool](https://developers.stellar.org/docs/tools/cli):

```
go run . -json -out vaults.json sentora-usdc
python3 scripts/second-check.py --registry ../registry --checker vaults.json sentora-usdc
```

`--registry` is a copy of the [registry](https://github.com/countheld/registry). The script exits 1 when a figure
differs by more than interest would explain, or a vault cannot be read. A deposit or withdrawal between the two
readings shows as a difference too: run both again.

**Can a DeFindex vault swap its money away?** The code lets its rebalance manager swap tokens, but only between tokens
the vault takes. On Meru Earn, Meru USDC, Beans USDC and Vaquita, a swap of USDC into XLM was simulated and refused as
an unsupported asset (error 116), and a swap of USDC into itself was refused by the exchange's router (error 200).
Nothing was signed or sent.

## What was not checked twice

- The sw-deJTRSY and earnUSDC tokens seen in linked wallets, and the other tokens in them generally: the second
  reading compares only the vault's own token.
- Who can change a vault, and when the operator last set its figure. The sections above say how those were checked.
- Whether the Stellar network's own data is right. Both sources read the same network.
- Whether somebody else agrees. Both readings were written by the same people: nobody outside has checked them.
