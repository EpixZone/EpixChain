#!/usr/bin/env python3
"""Tell whether the v0.8.0 binary will accept the time of the upgrade block.

    check_upgrade_block_time.py <rpc> <upgrade-height>
    check_upgrade_block_time.py <rpc> <from-height> <to-height>

EpixChain v0.7.6 runs CometBFT v0.39, which sets the time of a block to the
weighted median of every precommit in its last commit, the nil ones included.
CometBFT v0.40.1 only counts the precommits for the block. The block at the
upgrade height is built by v0.39 and replayed by v0.40.1, so when its last
commit holds a nil precommit that moves the median, the v0.8.0 binary stops
with "invalid block time" and the fallback binary is needed (see
docs/migrations/epix_v0.7.6_to_v0.8.0.md).

With one height, the answer comes from the commit of the height before it. A
node that halted at the upgrade has stored the upgrade block without applying
it and keeps serving that commit, so this works right after the halt. With two
heights, every block in the range is checked against its own header, which
shows how often the case comes up on a running chain.

Exit status: 0 accepted, 1 the fallback binary is needed, 2 cannot tell.
"""

import json
import sys
import urllib.request
from datetime import datetime, timezone

ABSENT, COMMIT, NIL = 1, 2, 3
FLAG_NAMES = {
    "BLOCK_ID_FLAG_ABSENT": ABSENT,
    "BLOCK_ID_FLAG_COMMIT": COMMIT,
    "BLOCK_ID_FLAG_NIL": NIL,
}


def rpc_get(url):
    with urllib.request.urlopen(url, timeout=20) as response:
        return json.load(response)["result"]


def nanoseconds(timestamp):
    """RFC 3339 with up to nine fractional digits to nanoseconds since the epoch."""
    date, _, fraction = timestamp.rstrip("Z").partition(".")
    base = datetime.strptime(date, "%Y-%m-%dT%H:%M:%S").replace(tzinfo=timezone.utc)
    return int(base.timestamp()) * 10**9 + int((fraction + "0" * 9)[:9])


def weighted_median(votes, strict):
    """The time at which the running voting power crosses half of the total."""
    remaining = sum(power for _, power in votes) // 2
    for time, power in sorted(votes):
        if (remaining < power) if strict else (remaining <= power):
            return time
        remaining -= power
    return None


def voting_powers(rpc, height):
    powers = {}
    page = 1
    while True:
        result = rpc_get(f"{rpc}/validators?height={height}&per_page=100&page={page}")
        for validator in result["validators"]:
            powers[validator["address"]] = int(validator["voting_power"])
        if len(powers) >= int(result["total"]):
            return powers
        page += 1


def flag_of(signature):
    flag = signature["block_id_flag"]
    return FLAG_NAMES[flag] if flag in FLAG_NAMES else int(flag)


def check(rpc, height, from_commit):
    """Compare the time v0.39 gave block `height` with what v0.40.1 accepts."""
    if from_commit:
        signed = rpc_get(f"{rpc}/commit?height={height - 1}")
        if not signed.get("canonical", False):
            return None
        commit, header_time = signed["signed_header"]["commit"], None
    else:
        block = rpc_get(f"{rpc}/block?height={height}")["block"]
        commit, header_time = block["last_commit"], nanoseconds(block["header"]["time"])

    powers = voting_powers(rpc, height - 1)
    signatures = [(s, flag_of(s)) for s in commit["signatures"]]
    present = [
        (nanoseconds(s["timestamp"]), powers[s["validator_address"]])
        for s, flag in signatures
        if flag != ABSENT
    ]
    for_block = [
        (nanoseconds(s["timestamp"]), powers[s["validator_address"]])
        for s, flag in signatures
        if flag == COMMIT
    ]
    v039_time = weighted_median(present, strict=False)
    if header_time is None:
        # the upgrade block is not readable yet, and v0.39 gave it this time
        header_time = v039_time
    accepted_times = (
        weighted_median(for_block, strict=True),
        weighted_median(for_block, strict=False),
    )
    nil_power = sum(powers[s["validator_address"]] for s, flag in signatures if flag == NIL)
    return {
        "height": height,
        "nil": sum(1 for _, flag in signatures if flag == NIL),
        "nil_power_percent": 100.0 * nil_power / sum(powers.values()),
        "accepted": header_time in accepted_times,
        "off_ms": min(abs(header_time - t) for t in accepted_times) / 1e6,
    }


def describe(result, upgrade_block):
    if result["accepted"]:
        verdict = "CometBFT v0.40.1 accepts its time"
    else:
        verdict = f"CometBFT v0.40.1 REFUSES its time (off by {result['off_ms']:.1f} ms)"
        if upgrade_block:
            verdict += ": the fallback binary is needed"
    return (
        f"block {result['height']}: {result['nil']} nil precommit(s) in its last commit "
        f"holding {result['nil_power_percent']:.1f}% of the voting power, {verdict}"
    )


def main():
    if len(sys.argv) not in (3, 4):
        print(__doc__, file=sys.stderr)
        return 2
    rpc, first = sys.argv[1].rstrip("/"), int(sys.argv[2])

    if len(sys.argv) == 3:
        result = check(rpc, first, from_commit=True)
        if result is None:
            print(
                f"block {first} is not stored on this node yet: run this again once "
                "the chain has halted at the upgrade height",
                file=sys.stderr,
            )
            return 2
        print(describe(result, upgrade_block=True))
        return 0 if result["accepted"] else 1

    last = int(sys.argv[3])
    with_nil = refused = 0
    for height in range(first, last + 1):
        result = check(rpc, height, from_commit=False)
        if result["nil"]:
            with_nil += 1
        if not result["accepted"]:
            refused += 1
            print(describe(result, upgrade_block=False))
    print(
        f"blocks {first}..{last}: {with_nil} with a nil precommit in the last commit, "
        f"{refused} that CometBFT v0.40.1 would refuse"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
