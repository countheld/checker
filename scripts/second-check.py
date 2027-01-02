#!/usr/bin/env python3
"""Works out each listed vault's figures again without the checker's code, and compares the two.

It shares nothing with the checker: it asks through the Stellar command line tool, by default on another company's
RPC server, and does its own sums. It follows the same method, so it checks the reading and the sums, not whether
the method is the right one. It only reads. It needs Python 3 and the `stellar` command line tool.

    go run . -json -out vaults.json
    python3 scripts/second-check.py --registry ../registry --checker vaults.json

It exits 1 when a figure differs, or a vault could not be read. Lending vaults earn interest with every ledger, so a
figure may move by what interest would add in the time between the two readings, and no more. A deposit or withdrawal
in between shows as a difference: run both again.
"""
import argparse
import csv
import datetime
import glob
import io
import json
import os
import subprocess
import sys
import time
from decimal import Decimal

NETWORK = "Public Global Stellar Network ; September 2015"
NOBODY = "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"  # asks, and can sign nothing
BLEND_V2 = "a41fc53d6753b6c04eb15b021c55052366a4c8e0e21bc72700f461264ec1350e"  # the only pool code believed
LENDING_POOLS = [  # where a linked wallet's deposits and loans are looked for
    "CAJJZSGMMM3PD7N33TAPHGBUGTB43OC73HVIK2L2G6BNGGGYOSSYBXBD",
    "CBAKAZUEJBAFA2DCGBRS2WKJT3FNIMJBHTFL76AY7XMAVEINQNNIQWAO",
    "CCCCIQSDILITHMM7PBSLVDT5MISSY7R26MNZXCX4H7J5JQ5FPIYOGYFS",
]
RATE = 10**12  # what Blend V2 scales its rates by
# The most interest a figure is allowed between the two readings, by the year, as a part of itself.
MOST_INTEREST = Decimal("0.2")
YEAR = 365 * 24 * 60 * 60
# What is compared, as (name in the checker's JSON, what it is called).
FIGURES = [
    ("claimed", "claimed"),
    ("in_contract", "in the contract"),
    ("in_wallets", "in linked wallets"),
    ("in_others", "in other contracts"),
    ("borrowed", "borrowed"),
    ("not_shown", "not shown"),
    ("operator_set", "operator can set"),
    ("owed", "pools are still owed"),
]


class Network:
    def __init__(self, rpc):
        self.rpc = rpc
        self.instances = {}

    def run(self, args, missing=()):
        """The tool's output. None if it failed with one of the errors in missing; a failed read is never a zero."""
        # The server's options go before "--": what follows it is for the contract.
        cut = args.index("--") if "--" in args else len(args)
        command = ["stellar", *args[:cut], "--rpc-url", self.rpc, "--network-passphrase", NETWORK, *args[cut:]]
        for _ in range(4):
            done = subprocess.run(command, capture_output=True, text=True, timeout=150)
            if done.returncode == 0:
                return done.stdout.strip()
            if any(error in done.stderr for error in missing):
                return None
            time.sleep(3)
        raise RuntimeError(done.stderr.strip()[-300:])

    def call(self, contract, function, *args, missing=()):
        out = self.run(["contract", "invoke", "--id", contract, "--source-account", NOBODY, "--send=no", "--",
                        function, *args], missing)
        return None if out is None else json.loads(out)

    def balance(self, token, who):
        # A Stellar asset's contract refuses to answer for an account with no trustline or no account at all.
        value = self.call(token, "balance", "--id", who, missing=("Error(Contract, #13)", "Error(Contract, #6)"))
        return 0 if value is None else int(value)

    def instance(self, contract):
        """The hash of the code a contract runs, and what it keeps beside it."""
        if contract not in self.instances:
            # AAAAFA== is the key of the contract's own entry.
            out = self.run(["contract", "read", "--id", contract, "--durability", "persistent", "--key-xdr",
                            "AAAAFA==", "--output", "json"])
            entry = json.loads(next(csv.reader(io.StringIO(out)))[1])["contract_instance"]
            kept = {}
            for item in entry["storage"] or []:
                key = plain(item["key"])
                kept[" ".join(map(str, key)) if isinstance(key, list) else key] = plain(item["val"])
            code = entry["executable"].get("wasm") if isinstance(entry["executable"], dict) else None
            self.instances[contract] = (code, kept)
        return self.instances[contract]


def plain(value):
    """A value as the tool writes it, without its type names."""
    if not isinstance(value, dict):
        return value
    (kind, inner), = value.items()
    if kind == "map":
        return {key if isinstance(key, str) else json.dumps(key): plain(entry["val"])
                for entry in inner for key in [plain(entry["key"])]}
    if kind == "vec":
        return [plain(item) for item in inner]
    return inner


def wallets_in_pools(net, asset, wallets):
    """What the wallets have put into the lending pools in the asset, and what they owe them in it."""
    put = owed = 0
    for wallet in wallets:
        for pool in LENDING_POOLS:
            positions = net.call(pool, "get_positions", "--address", wallet)
            have = {}
            for part in ("supply", "collateral"):
                for index, units in (positions.get(part) or {}).items():
                    have[int(index)] = have.get(int(index), 0) + int(units)
            debts = {int(index): int(units) for index, units in (positions.get("liabilities") or {}).items()}
            if not have and not debts:
                continue
            assets = net.call(pool, "get_reserve_list")
            for index in set(have) | set(debts):
                if assets[index] != asset:
                    continue
                rates = net.call(pool, "get_reserve", "--asset", asset)["data"]
                put += have.get(index, 0) * int(rates["b_rate"]) // RATE
                owed += -(-debts.get(index, 0) * int(rates["d_rate"]) // RATE)  # a debt is rounded up
    return put, owed


def strategies(net, vault, asset, allocations):
    """What a DeFindex vault's strategies hold for it in lending pools."""
    total = 0
    for part in allocations:
        strategy, amount = part["strategy_address"], int(part["amount"])
        if amount <= 0:
            continue
        kept = net.instance(strategy)[1]
        config, reserves = kept.get("Config"), kept.get("Reserves")
        if not (isinstance(config, dict) and "pool" in config
                and isinstance(reserves, dict) and "total_b_tokens" in reserves):
            continue  # not a lending strategy
        pool = config["pool"]
        if net.instance(pool)[0] != BLEND_V2:
            continue
        positions = net.call(pool, "get_positions", "--address", strategy)
        reserve = net.call(pool, "get_reserve", "--asset", asset)
        index = str(reserve["config"]["index"])
        units = sum(int((positions.get(side) or {}).get(index, 0)) for side in ("supply", "collateral"))
        # The smaller of what the vault and the strategy record, cut if the pool holds less than the strategy says.
        mine = min(amount, int(net.call(strategy, "balance", "--from", vault)))
        recorded = int(reserves["total_b_tokens"])
        if units < recorded:
            mine = mine * units // recorded
        total += min(mine, units * int(reserve["data"]["b_rate"]) // RATE)
    return total


def read(net, entry):
    """One vault's figures, each in the token's smallest unit."""
    vault, kind = entry["contract"], entry["reader"]
    holders, wallets, others, extra = [vault], [], 0, {}
    if kind == "upshift":
        claimed = int(net.call(vault, "total_assets"))
        asset = net.call(vault, "query_asset")
        listed = dict.fromkeys(net.call(vault, "get_subaccounts"))
        wallets = [w for w in listed if w.startswith("G") and w != vault]
        extra["operator_set"] = int(net.call(vault, "get_deployed_assets"))
    elif kind == "untangled":
        claimed = int(net.call(vault, "total_assets"))
        kept = net.instance(vault)[1]
        asset, wallets = kept["AssetAddress"], [kept["Treasury"]]
        extra["operator_set"] = claimed
    elif kind == "defa":
        claimed = int(net.call(vault, "get_active_tvl"))
        asset, owed = None, 0
        for pool in net.instance(vault)[1]["AllowedPool"]:
            kept = net.instance(pool)[1]
            if not kept.get("UsdcToken"):
                continue  # never opened
            asset = kept["UsdcToken"]
            holders.append(pool)
            if "AmountRaised" in kept:
                owed += max(0, int(kept["PrincipleToRepay"]))
        extra["owed"] = owed
    elif kind == "defindex":
        funds = net.call(vault, "fetch_total_managed_funds")
        if len(funds) != 1:
            raise RuntimeError("a vault with several tokens is not read")
        asset, claimed = funds[0]["asset"], int(funds[0]["total_amount"])
        others = strategies(net, vault, asset, funds[0]["strategy_allocations"])
    else:
        raise RuntimeError(f"no reading for the kind {kind!r}")
    in_contract = sum(net.balance(asset, holder) for holder in holders)
    in_wallets = sum(net.balance(asset, wallet) for wallet in wallets)
    put, borrowed = wallets_in_pools(net, asset, wallets)
    others += put
    not_shown = max(0, min(claimed, claimed - in_contract - in_wallets - others + borrowed))
    return {"claimed": claimed, "in_contract": in_contract, "in_wallets": in_wallets, "in_others": others,
            "borrowed": borrowed, "not_shown": not_shown, **extra}


def from_checker(result):
    """The same figures from one vault of the checker's JSON, in the smallest unit, and the token's decimals."""
    report = result["report"]
    scale = 10 ** report["asset"]["decimals"]
    written = {name: report.get(name) for name, _ in FIGURES}
    if report.get("by_hand"):
        written["operator_set"] = report["by_hand"]["amount"]
    if report.get("loans"):
        written["owed"] = report["loans"]["owed"]
    figures = {name: int(Decimal(value) * scale) for name, value in written.items() if value is not None}
    return figures, report["asset"]["decimals"]


def differs(one, other, seconds):
    return abs(one - other) > MOST_INTEREST * seconds / YEAR * max(abs(one), abs(other))


def main():
    options = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    options.add_argument("--registry", default="../registry", help="a copy of github.com/countheld/registry")
    options.add_argument("--checker", help="the checker's JSON, to compare with")
    options.add_argument("--rpc", default="https://rpc.lightsail.network/", help="a Stellar mainnet RPC server")
    options.add_argument("vaults", nargs="*", help="vault ids; all when none is given")
    args = options.parse_args()

    entries = {}
    for path in sorted(glob.glob(os.path.join(args.registry, "vaults", "*.json"))):
        with open(path, encoding="utf-8") as file:
            entry = json.load(file)
        entries[entry["id"]] = entry
    if not entries:
        sys.exit(f"no vaults in {args.registry}")
    unknown = [name for name in args.vaults if name not in entries]
    if unknown:
        sys.exit(f"not in the registry: {', '.join(unknown)}")
    theirs = {}
    if args.checker:
        with open(args.checker, encoding="utf-8") as file:
            theirs = {result["id"]: result for result in json.load(file)}

    net, wrong = Network(args.rpc), 0
    for name in args.vaults or entries:
        try:
            mine = read(net, entries[name])
        except (RuntimeError, subprocess.TimeoutExpired, KeyError, TypeError, ValueError) as error:
            print(f"{name}: COULD NOT READ: {error}", flush=True)
            wrong += 1
            continue
        if not args.checker:
            print(f"{name}: " + ", ".join(f"{label} {mine[key]}" for key, label in FIGURES if key in mine), flush=True)
            continue
        if "report" not in theirs.get(name, {}):
            print(f"{name}: THE CHECKER HAS NO REPORT FOR IT", flush=True)
            wrong += 1
            continue
        checker, decimals = from_checker(theirs[name])
        when = datetime.datetime.fromisoformat(theirs[name]["report"]["time"].replace("Z", "+00:00"))
        seconds = max(60, int(time.time() - when.timestamp()))
        print(f"{name}, read {seconds // 60} min after the checker: checker, second reading", flush=True)
        for key, label in FIGURES:
            if key not in mine and key not in checker:
                continue
            if key not in mine or key not in checker:
                verdict, one, two = "DIFFERS: only one reading has it", checker.get(key), mine.get(key)
            else:
                one, two = checker[key], mine[key]
                verdict = "DIFFERS" if differs(one, two, seconds) else "same" if one == two else "same but for interest"
            wrong += verdict.startswith("DIFFERS")
            shown = ["-" if v is None else f"{Decimal(v).scaleb(-decimals):,f}" for v in (one, two)]
            print(f"  {label:22} {shown[0]:>28} {shown[1]:>28}  {verdict}", flush=True)
    print(f"{wrong} differences or failed readings" if wrong else "the two readings agree")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
