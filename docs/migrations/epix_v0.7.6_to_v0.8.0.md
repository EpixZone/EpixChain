# EpixChain v0.7.6 -> v0.8.0 upgrade

For validators, node operators and relayer operators. `v0.7.x_to_v0.8.0.md` in this directory is the upstream guide for
chains that integrate Cosmos EVM; this note is what the upgrade means for a node on `epix_1916-1`.

v0.8.0 moves EpixChain to Cosmos EVM v0.8.0: Cosmos SDK v0.55.2, CometBFT v0.40.1 and ibc-go v11.3.0, built with
Go 1.26.12. It is a coordinated upgrade: governance schedules the plan `v0.8.0` at a height, every node stops there on
v0.7.6 and continues on v0.8.0.

## What the upgrade does to the chain

- Runs the three module migrations Cosmos SDK v0.55 adds: `auth` 6 -> 7, `staking` 5 -> 6, `feegrant` 2 -> 3. No store
  is added or removed.
- Turns on consensus key rotation (`MsgRotateConsPubKey`) with a fee of 1 EPIX, which is burned, and creates the
  `key_rotation_fee_pool` module account that fee passes through.
- Repairs the IBC channels that were opened while the chain ran v0.5.x. That release line stored a channel's next send
  sequence under a key no later release reads, so `channel-1` and `channel-2` have had no send sequence since the
  chain left that release line, and every transfer out of them fails with `sequence send not found`. The upgrade
  writes the sequence back from the value v0.5.x stored and removes the three old keys. `channel-0` (Osmosis) already
  has its sequence and is not touched.
- Changes nothing else in IBC: clients, connections, channels, packet commitments, receipts, acknowledgements, escrow
  and denom traces are byte for byte the same before and after the upgrade block.

The upgrade log on a node shows each of these steps, and ends with one line per IBC channel giving its state and
sequences.

## Before the upgrade height

1. Build `epixd` from the `v0.8.0` tag with Go 1.26.12 (`make build`, binary in `build/epixd`). Build on the OS
   release the node runs on: a binary built against a newer glibc does not start on Ubuntu 22.04.
2. Build the fallback binary as well and keep it next to the node: `make build-v080-blocktime-fallback` (binary in
   `build/epixd-v080-blocktime-fallback`). It is only used in the case described under
   [If the node stops with "invalid block time"](#if-the-node-stops-with-invalid-block-time), but in that case every
   validator needs it at once.
3. Set `double_sign_check_height = 0` in `config.toml`. With any other value a validator applies the upgrade and then
   refuses to start consensus (`found signature from the same key`), because the last blocks before the halt carry
   its own signature.
4. Cosmovisor users: put the v0.8.0 binary in `upgrades/v0.8.0/bin/epixd`.

No `app.toml` or `config.toml` setting has to change for v0.8.0. A v0.7.6 home directory starts as it is.

## At the upgrade height

Every node logs `UPGRADE "v0.8.0" NEEDED at height: <H>` and stops producing blocks. The process does not always exit
by itself: without Cosmovisor, stop it, then start the v0.8.0 binary on the same home directory.

The new binary replays the block at the upgrade height, runs the upgrade (the log ends with
`EpixChain v0.8.0 upgrade complete`) and joins consensus. Blocks resume once validators holding more than two thirds
of the stake are up.

Check afterwards:

```bash
epixd query upgrade applied v0.8.0          # the upgrade height
epixd query upgrade module-versions         # auth 7, staking 6, feegrant 3
epixd query staking params                  # key_rotation_fee 1000000000000000000aepix
epixd query ibc channel channels            # every channel in the state it had before
```

## If the node stops with "invalid block time"

Symptom: the v0.8.0 binary exits right after it starts, on every node, with

```
error during handshake: error on replay: invalid block time. Expected <time>, got <time>
```

Nothing is damaged when this happens. The block was not applied, and the home directory is in the state the halt left
it in.

Cause: CometBFT v0.39 (in v0.7.6) sets the time of a block to the weighted median of all precommits in its last
commit, including the precommits for nil. CometBFT v0.40.1 only counts precommits for the block. The block at the
upgrade height is built under the old rule and replayed under the new one. When a validator precommitted nil on the
block before it and that vote moves the median, the two rules give different times and v0.40.1 refuses the block. On
mainnet about one block in 700 is like this, so the chance at any one upgrade is small, but it cannot be ruled out
ahead of time: it depends on the votes of the last block before the halt.

To know right after the halt, before starting the new binary, run this against the RPC of a halted node:

```bash
python3 scripts/v080-blocktime-fallback/check_upgrade_block_time.py http://localhost:26657 <H>
```

It prints whether CometBFT v0.40.1 accepts the upgrade block, and exits with status 1 when the fallback is needed.

Recovery:

1. Every validator starts the fallback binary on the same home directory. The log has the line
   `block time fallback: the block at the v0.8.0 upgrade height may carry the CometBFT v0.39 median time`.
2. The upgrade runs and blocks resume, as with the stock binary.
3. Once the chain is past the upgrade height, each node can go back to the stock v0.8.0 binary at any restart, one
   node at a time. Both binaries can run in the validator set together.

The fallback binary is the v0.8.0 code plus one CometBFT patch
(`scripts/v080-blocktime-fallback/cometbft-v0.40.1.patch`). It accepts the old time rule for one block only, the block
at the height of the pending `v0.8.0` plan, and only while that plan is pending on the node. Every other block is
validated as in the stock binary, and the application state both binaries produce is the same. It reports itself as
`<version>-blocktime-fallback`.

A node that is set up later by replaying blocks through the upgrade height (a new archive node, or a node restored
from a backup taken before the upgrade) meets the same block, and needs the fallback binary for the same step if the
network did. A node that state syncs to a height after the upgrade is not affected.

If the fallback binary cannot be used, the other way out is to call the upgrade off: every validator starts the
v0.7.6 binary again with `--unsafe-skip-upgrades <H>`. The chain logs `UPGRADE "v0.8.0" SKIPPED at <H>`, continues
on v0.7.6, and the upgrade is proposed again for a later height. This needs the same flag on validators holding more
than two thirds of the stake.

Do not run `epixd rollback --hard` to get past this. It deletes the upgrade block, which the validators have already
signed.

## Clients, wallets and relayers

- Relayers: stop the relayer shortly before the upgrade height and start it again once blocks resume. Packets sent
  before the halt and not yet relayed are delivered afterwards. No client update or channel handshake is needed, and
  the relayer configuration does not change.
- The governance `v1beta1` query service is gone in Cosmos SDK v0.55. `/cosmos/gov/v1beta1/...` REST routes and the
  matching gRPC queries answer `unknown service cosmos.gov.v1beta1.Query`. Use `/cosmos/gov/v1/...`.
- `SIGN_MODE_TEXTUAL` is removed. A transaction signed in that mode is rejected. Direct and Amino JSON signing, and
  Ethereum transactions, are unchanged.
- JSON-RPC, the precompiles and their addresses, and the EVM chain id are unchanged.

## Consensus key rotation

A validator can replace its consensus key with `epixd tx staking rotate-cons-pub-key`. The fee is 1 EPIX. CometBFT
starts using the new key two blocks after the transaction, and a validator can rotate once per unbonding period.

Keep the consensus parameter `validator.pub_key_types` at `ed25519`. Vote extensions carry a signature of the
validator's consensus key, and their size limit is set for that key type.
