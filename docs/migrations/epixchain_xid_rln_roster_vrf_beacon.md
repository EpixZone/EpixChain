# EpixChain: attested VRF beacons, attested validator sets and the xID RLN roster

Three additions that let EpixNet nodes verify on their own, against the
attested chain state, data they currently take from an RPC endpoint, from
block headers or from an owner-signed list.

## What changes

### VRF beacon in the vote extension

- `xid.v1.AttestationVoteExtension` gains `vrf_beacon` (field 7) and
  `vrf_beacon_height` (field 8). `ExtendVote` fills them with the latest
  `x/vrf` beacon. CometBFT signs the whole extension with the validator's
  consensus key, and the next block carries every extension in its injected
  `ExtendedCommitInfo` (tx[0]), so a light client can prove the beacon at any
  height from block data, against the validator set it already verifies.
- `VerifyVoteExtension` rejects an extension whose beacon is not the chain's
  latest beacon at that height. An extension without a beacon is accepted.
- Because `beacon[N] = sha256(beacon[N-1] || block_hash[N] || proposer[N] ||
  time[N] || data_hash[N])`, every field after the anchor is in a verified
  header: one attested beacon plus verified headers proves the later ones.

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
- The upgrade plan is named `v0.7.6` (`UpgradeName_v0_7_6` in
  `evmd/upgrades.go`). Its handler only runs the module migrations, and none
  is pending: a validator that reaches the upgrade height on a binary without
  this handler stops with `UPGRADE "v0.7.6" NEEDED`.
- No store migration: all new fields start empty, and the state digest is
  unchanged until the first commitment is set.
- Vote extensions stay compatible in both directions during the switch: an
  older binary ignores the three new fields, and the new binary accepts
  extensions without a beacon or without a validator set hash.

## Clients

- Old EpixNet nodes ignore the new fields.
- EpixNet nodes that verify beacons read them from the vote extensions in
  block `h + 2` (the extensions signed at `h + 1` carry the beacon of `h`).
- EpixNet nodes can follow validator set changes from the vote extensions in
  block `h + 1` (the extensions signed at `h` carry the hash of the set of
  `h + 1`), without verifying CometBFT headers.
- EpixNet nodes build the channel RLN roster from `RlnRoster`, verified
  against the attested digest, instead of an owner-signed roster.
