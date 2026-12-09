# EpixChain: attested VRF beacons, attested validator sets and the xID RLN roster

Three additions that let EpixNet nodes verify on their own, against the
attested chain state, data they currently take from an RPC endpoint, from
block headers or from an owner-signed list.

## What changes

### VRF beacon in the vote extension

- `xid.v1.AttestationVoteExtension` gains `vrf_beacon` (field 7) and
  `vrf_beacon_height` (field 8). `ExtendVote` fills them with the latest
  `x/vrf` beacon while the beacon is enabled. While `enabled` is false it
  leaves both fields empty. CometBFT signs the whole extension with the
  validator's consensus key, and the next block carries the extensions in its
  injected `ExtendedCommitInfo` (tx[0]).
- `VerifyVoteExtension` rejects an extension whose beacon is not the chain's
  latest beacon at that height. An extension without a beacon is accepted.
  Each validator runs this check on the precommits it receives. Nothing checks
  the beacon again when the proposer puts the extensions into tx[0], or when
  `PreBlock` stores them as attestations. So one signed extension in a block,
  or one stored attestation, only proves what that validator signed.
- A light client proves a beacon the way it follows the validator set: it
  verifies each extension signature against the validator set it trusts, and
  accepts a `(vrf_beacon, vrf_beacon_height)` pair only when more than 2/3 of
  that voting power signed the same pair. A wrong pair from a faulty
  validator is outvoted on the client.
- The beacon formula is `beacon[N] = sha256(beacon[N-1] || block_hash[N] ||
  proposer[N] || time[N])`. The hash input is the concatenation, with no
  separators, of four ASCII strings:
  - `beacon[N-1]` as 64 lowercase hex characters, empty for the first beacon
  - the block hash as 64 lowercase hex characters
  - the proposer's consensus address as a bech32 string (`epixvalcons1...`)
  - the block time as decimal Unix seconds
- There is no `data_hash` term. The code also hashes `header.DataHash`, but
  that field is always empty in the header the module reads, so it adds
  nothing. The block hash already commits to the transactions.
- All four inputs are in a block header, so a client that holds one attested
  beacon and verified headers can compute the later beacons. This stops at a
  gap: if the beacon was turned off for some blocks, `beacon[N-1]` in the
  formula is the last beacon stored before the gap.

### What the beacon proves and what it does not

The attestation proves which beacon the chain computed. It does not make the
beacon unbiased or unpredictable. The module is called `x/vrf`, but the beacon
is a hash of public block header data, not the output of a verifiable random
function. There is no secret key and no proof.

- The proposer of block `N` chooses the transactions and their order, so it
  can build several versions of the block and propose the one whose beacon it
  prefers. It can also skip its turn.
- Any validator can shift `beacon[N]` through its precommit for block `N-1`.
  The precommit (timestamp, signature, vote extension) is carried by block
  `N` and changes the block hash and the block time.
- A user who gets a transaction into block `N` changes `beacon[N]` too.
- The beacon is public as soon as the block is proposed, and most of its
  inputs are known before that.
- `getMultiBlockBeacon(endHeight, blocks)` is not stronger than
  `getBeacon(endHeight)`. Every beacon already includes the previous one, and
  whoever shapes the last block of the range has seen all earlier beacons.

A validator who can profit from an outcome can bias it. The beacon is not
suitable for high-value outcomes. `precompiles/vrf/README.md` says what
contracts can use it for and shows the commit, then settle at a later height
pattern.

### x/vrf fixes

- `lookback_blocks` must be between 1 and 100000. A larger value is rejected
  in `MsgUpdateParams` and in genesis. Before, a value above the chain height
  turned pruning off and one beacon per block was kept forever.
- Pruning removes at most 1000 beacons per block, oldest first. With one
  beacon expiring per block nothing changes in normal operation. After
  `lookback_blocks` is lowered, or after a genesis import with many beacons,
  the backlog is removed over several blocks. During that time `getBeacon`
  can still return beacons older than the lookback window.
- While `enabled` is false no beacon is written. The precompile's
  `latestBeacon()` now reverts with "VRF beacon is disabled", and the
  `LatestBeacon` query (gRPC, `GET /vrf/v1/beacon/latest`,
  `epixd query vrf latest-beacon`) returns `FailedPrecondition`. Before, both
  kept returning the last beacon written before the switch. Vote extensions
  carry no beacon while it is off. Before, validators kept signing the last
  stored beacon as the current one. `getBeacon`, `getMultiBlockBeacon` and the
  `GetBeacon` query are unchanged and still serve stored heights.
- `MsgUpdateParams` replaces all params. A proposal that leaves out
  `enabled` sets it to false and turns the beacon off. Always write
  `"enabled": true` together with `lookback_blocks`.
- Genesis import only restores beacons below the height the chain starts at.
  A genesis file from `export --for-zero-height`, or one whose
  `initial_height` was edited down, carries beacons at heights the new chain
  has not reached. Those are dropped. A normal export, which continues at the
  next height, keeps all its beacons. Genesis validation also rejects a
  beacon at height 0 and a beacon that is not hex.
- `GET /vrf/v1/beacon/latest` works. It returned HTTP 400 on every node,
  because the `/vrf/v1/beacon/{height}` route was matched first.

### Next validator set hash in the vote extension

- `xid.v1.AttestationVoteExtension` gains `next_validators_hash` (field 9, 32
  bytes). `ExtendVote` fills it with `NextValidatorsHash` from its request:
  the hash of the validator set of the next height, exactly as the header of
  the block being voted on commits to it. Every correct validator voting at a
  height holds the same value, whichever block of that height is decided,
  because CometBFT rejects a block whose header carries another one.
- CometBFT signs the whole extension with the validator's consensus key, so a
  client that trusts the validator set of one height can follow the set as it
  changes: it checks that more than 2/3 of the voting power it trusts signed
  one hash at a height, fetches the validator set of the next height from any
  endpoint, and requires it to hash to that value (CometBFT's
  `ValidatorSet.Hash`). It no longer has to verify block headers for that.
- `VerifyVoteExtension` rejects a hash that is not 32 bytes long. It does not
  compare the value: the request carries no header, and a value derived from
  staking state that disagreed with CometBFT's would reject honest
  precommits. A wrong value from a faulty validator is outvoted on the client
  instead. An extension without a hash is accepted.

### RLN commitments on linked identities

- `xid.v1.LinkedIdentity` gains `rln_commitment` (field 7): an RLN membership
  commitment, 64 lowercase hex characters: the 32-byte little-endian encoding
  of a nonzero BN254 scalar field element (the serialization zerokit and
  EpixNet use).
- `MsgLinkIdentity` may carry it in `identity.rln_commitment`. The new
  `MsgSetRlnCommitment` lets the name owner set or clear it for an active
  identity that is already linked.
- A link replaces the whole identity record, on both paths. A
  `MsgLinkIdentity` for an address that is already linked, sent without
  `identity.rln_commitment` (for example to change the label), clears the
  commitment the identity holds. The identity leaves the roster and another
  identity can take that commitment. Send the commitment again with the
  re-link to keep it, or use `MsgSetRlnCommitment` to change only the
  commitment.
- CLI: `epixd tx xid link-identity [name] [tld] [address] [label]
  --rln-commitment <hex>` and
  `epixd tx xid set-rln-commitment [name] [tld] [address] [commitment]`
  (leave the commitment out to clear it).
- The xID precompile's `linkIdentity` gains a fifth argument:
  `linkIdentity(name, tld, identityAddress, label, rlnCommitment)`, with `""`
  for none. Linking an address that is already linked to the name replaces
  its commitment, so a computer linked before the upgrade gets one by being
  linked again. This changes the method's selector from `0xff139194` to
  `0x7832ca39`: a caller of the four-argument form fails after the upgrade,
  so the xID xite update ships at the upgrade height.
- A commitment belongs to one identity at a time (new store prefix
  `prefixRlnCommitment`, indexing commitment -> identity). Revoking the
  identity releases its commitment.
- The commitment is part of the domain leaf, so it is covered by the attested
  xID state digest. `json:"rln_commitment,omitempty"` keeps every existing
  leaf, and so every existing digest, byte-identical.
- New query `RlnRoster` (`GET /xid/v1/rln_roster`, paginated) lists every
  active commitment in commitment order. Each entry can be checked against the
  attested digest with `ResolveWithProof` for its name.

## Upgrade

- Consensus-breaking: new message type, new store prefix, new state written by
  `LinkIdentity`/`SetRlnCommitment`, a changed precompile method, and a new
  reject rule in `VerifyVoteExtension`. Ship it in a coordinated upgrade at an
  agreed height.
- The x/vrf fixes change results only in states mainnet has not been in:
  `latestBeacon()` reverts only while the beacon is turned off, the pruning
  limit only matters with more than 1000 expired beacons in one block, and
  the `lookback_blocks` limit only rejects values above 100000. With the
  beacon on, `latestBeacon()` costs the same gas as before.
- The upgrade plan is named `v0.7.6` (`UpgradeName_v0_7_6` in
  `evmd/upgrades.go`). A validator that reaches the upgrade height on a
  binary without its handler stops with `UPGRADE "v0.7.6" NEEDED`.
- The handler does three things, in this order:
  1. It runs the module migrations. None is pending.
  2. It rebuilds the xID name tree once (`ResetAndRebuildTree`). From v0.7.6
     a precompile write updates only the leaf of its own name. Before, it
     rebuilt the whole tree. The rebuild deletes every stored leaf index and
     tree node and builds them again from the name records, with leaf
     indexes in sorted order (by TLD, then name).
  3. It deletes the attestations of old digests
     (`PruneAttestationsExcept`). Before v0.7.6 a precompile write stored a
     new digest without deleting the attestations of the one it replaced.
     The attestations of the digest that is current after the rebuild are
     kept.
- What the rebuild changes:
  - Name records, profiles, DNS records and identities are not changed.
  - If the tree is already a clean sorted rebuild at the upgrade height, the
    digest stays the same and its attestations are kept. This is the case
    when the last xID writes before the upgrade went through the precompile.
  - Otherwise the digest and the `leaf_index` of names change in the upgrade
    block, and the attestations of the old digest are deleted. This happens
    when a Cosmos `MsgRegisterName` added a name that does not sort last and
    no precompile write followed it, or after a Cosmos xID message that
    spelled a name with uppercase letters.
  - In both cases the height stored with the digest becomes the upgrade
    height.
  - The upgrade log has the line `rebuilt the xID name tree` with the new
    digest and `changed=true` or `changed=false`.
- What the attestation cleanup changes:
  - It deletes at most 1,000,000 keys in the upgrade block. Every block
    with an xID precompile write that changed the digest left one set
    behind, so the number of sets follows the number of such writes, not the
    number of names. With 21 validators a set holds about 44 keys, so the
    limit covers about 22,000 old digests.
  - The upgrade log has the line `removed xID attestations of old digests`
    with the number of keys. If it says `more_left=true`, the rest stays in
    the store. Count the leftover keys on a mainnet export before the
    upgrade if you want to be sure the limit is enough.
  - `QueryAttestations` for an old digest returns no attestations afterwards.
- No migration of records: all new fields start empty. The new
  `rln_commitment` field does not change a leaf until a commitment is set.
- Vote extensions stay compatible in both directions during the switch: an
  older binary ignores the three new fields, and the new binary accepts
  extensions without a beacon or without a validator set hash.

## Clients

- Old EpixNet nodes ignore the new fields.
- EpixNet nodes that verify beacons read them from the vote extensions in
  block `h + 2` (the extensions signed at `h + 1` carry the beacon of `h`).
  They count a `(vrf_beacon, vrf_beacon_height)` pair only when more than 2/3
  of the voting power they trust signed it. A single extension is not proof.
  While the beacon is turned off the extensions carry no pair, so there is no
  beacon to prove for those heights. This is not a sign of an old binary or
  of an attack.
- EpixNet nodes can follow validator set changes from the vote extensions in
  block `h + 1` (the extensions signed at `h` carry the hash of the set of
  `h + 1`), without verifying CometBFT headers.
- EpixNet nodes build the channel RLN roster from `RlnRoster`, verified
  against the attested digest, instead of an owner-signed roster.
- A digest, a `leaf_index` or a proof fetched before the upgrade height may
  not be valid after it. Fetch them again after the upgrade. If the digest
  changed, it has no attestations at first and becomes final again once the
  validators have attested it in the following blocks.
