# VRF beacon precompile

Address: `0x0000000000000000000000000000000000000901`. All methods are views.

```solidity
interface IVRF {
    // Beacon of one block, or bytes32(0) when it is not available.
    function getBeacon(uint64 blockHeight) external view returns (bytes32 beacon);

    // Beacon of the newest block that has one, and the height of that block.
    function latestBeacon() external view returns (bytes32 beacon, uint64 blockHeight);

    // sha256 over the beacons of `blocks` blocks ending at `endHeight`,
    // or bytes32(0) when one of them is not available.
    function getMultiBlockBeacon(uint64 endHeight, uint64 blocks) external view returns (bytes32 beacon);
}
```

Read this page before you build on it. The name says VRF, but the beacon is
not the output of a verifiable random function, and it is not safe for every
use.

## What the beacon is

At the end of every block the chain stores one 32-byte value:

```
beacon[N] = sha256(beacon[N-1] || block_hash[N] || proposer[N] || block_time[N])
```

There is no secret key and no proof. It is a hash of public block header data,
chained to the previous beacon.

Timing, for a transaction that runs in block `B` (`block.number == B`):

- `getBeacon(B)` returns zero. The beacon of a block is written when the block
  ends, after all its transactions.
- `getBeacon(B - 1)` is the newest beacon, and `latestBeacon()` returns
  `(beacon[B - 1], B - 1)`.
- Beacons are kept for `lookback_blocks` blocks (256 by default, set by
  governance). `getBeacon` normally returns zero for older heights. It can
  still return an older beacon in two cases: for some blocks after governance
  lowers `lookback_blocks` (at most 1000 old beacons are removed per block),
  and while the beacon is turned off (nothing is pruned then). Do not treat
  "older than the window" as "zero" without calling `getBeacon`.

Other cases to know:

- `getBeacon` and `getMultiBlockBeacon` return `bytes32(0)` when a beacon is
  missing. Zero always means "not available". Never use it as a random value.
- `latestBeacon()` returns `(0, 0)` on a chain that has no beacon yet. From
  v0.7.6 it reverts while governance has the beacon turned off. While it is
  off no beacons are written, so `getBeacon` returns zero for those heights
  for good.
- `getMultiBlockBeacon` reverts when `blocks` is 0 or above 256, or when
  `endHeight` is smaller than `blocks`.

## What it cannot do

- **It is not secret.** Everyone can compute `beacon[N]` as soon as block `N`
  is proposed. `latestBeacon()` and `getBeacon` of any past height return
  values that were public before your transaction was sent. A contract that
  takes a guess and pays out in the same transaction is won every time by
  anyone who reads the beacon first.
- **The block proposer can bias it.** The proposer of block `N` chooses the
  transactions and their order, so it can build many versions of the block and
  propose the one with the beacon it likes. It can also skip its turn.
- **Any validator can bias it.** A validator's precommit for block `N - 1` is
  carried by block `N` and changes its hash and its time. A validator does not
  have to be the proposer to shift the beacon.
- **A transaction in the same block changes it.** The beacon of a block
  depends on the transactions in that block. Someone who sends a transaction
  into the target block can try different versions of it.
- **`getMultiBlockBeacon` is not stronger than `getBeacon(endHeight)`.** Each
  beacon already includes the one before it, and whoever shapes the last block
  of the range has seen all earlier beacons. One party decides the result, not
  one per block.

A validator who can profit from the outcome can bias it. Do not use the beacon
for high-value outcomes: lotteries, large bets, valuable mints, or anything
where a validator, or someone who can pay a validator, gains from a chosen
result.

## What it is fine for

Outcomes that nobody who helps build blocks has a reason to bend: game
effects, cosmetic traits, tie-breaks, picking an order, small-stake games
where the most a cheater can win is not worth the effort.

## Pattern: commit, then settle at a later height

Never decide an outcome in the transaction that makes the choice. Split it in
two steps.

1. **Commit.** The user makes the choice (the bet, the mint, the entry) in a
   transaction. The contract stores it together with a target height:
   `target = block.number + DELAY`, with `DELAY` at least 2. After this
   nothing about the choice can change.
2. **Settle.** In a later transaction, once `block.number > target`, the
   contract reads `getBeacon(target)`.
   - Not zero: derive the outcome from the beacon and pay.
   - Zero: the beacon is not available. Do not derive anything from it.
3. **Expiry.** A beacon is pruned once it is older than the lookback window,
   so settle within 256 blocks after the target. Later than that,
   `getBeacon(target)` normally returns zero and the outcome is lost. The
   contract must say what happens then. Decide expiry from the value
   `getBeacon` returns, not from `block.number` alone: an old beacon can stay
   readable for a while (see Timing).

Why at least 2 blocks: the beacon of the block that holds the commit depends
on the commit transaction itself, so its sender could try versions of it until
one wins. The target has to be a later block, and one more block of margin
keeps the commit clear of it. A longer delay does not protect against
validators. It only gives users more time.

Rules that keep the pattern sound:

- Fix the target height at commit time. Never let the caller pick or change it
  at settle time, and never settle with `latestBeacon()`.
- Mix your own data into the outcome, for example
  `keccak256(abi.encode(beacon, address(this), commitId))`. The beacon is the
  same for every contract and every caller.
- Let anyone call settle, and run a keeper that does. If only the player can
  settle and an expired commit is refunded, a player who sees a losing beacon
  just waits until it expires.
- Decide who bears an expired commit. A refund is simple, but see the point
  above.

A minimal sketch. It leaves out house funding, bet limits and access control,
and it is not audited.

```solidity
// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

interface IVRF {
    function getBeacon(uint64 blockHeight) external view returns (bytes32 beacon);
}

contract CoinFlip {
    IVRF constant VRF = IVRF(0x0000000000000000000000000000000000000901);

    uint64 constant DELAY = 2; // blocks between commit and target, at least 2

    struct Bet {
        address player;
        uint64 target; // height whose beacon decides the bet
        bool heads;
        uint256 stake;
    }

    mapping(uint256 => Bet) public bets;
    uint256 public nextId;

    // Step 1: record the choice and the height that will decide it.
    function commit(bool heads) external payable returns (uint256 id) {
        id = nextId++;
        bets[id] = Bet(msg.sender, uint64(block.number) + DELAY, heads, msg.value);
    }

    // Step 2: anyone may settle once the target block is over.
    function settle(uint256 id) external {
        Bet memory bet = bets[id];
        require(bet.player != address(0), "no such bet");
        require(block.number > bet.target, "target block not finished");
        delete bets[id];

        bytes32 beacon = VRF.getBeacon(bet.target);
        if (beacon == bytes32(0)) {
            // Not available: nobody settled within the lookback window, or
            // the beacon was turned off at the target height. There is no
            // outcome, so the stake goes back.
            payable(bet.player).transfer(bet.stake);
            return;
        }

        bool heads = uint256(keccak256(abi.encode(beacon, address(this), id))) % 2 == 0;
        if (heads == bet.heads) {
            payable(bet.player).transfer(bet.stake * 2);
        }
    }
}
```

Even with this pattern the limits above stay: a validator who cares about the
result of a bet can bias the beacon of the target block. Keep the stakes
small.
