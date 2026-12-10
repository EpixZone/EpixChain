# EpixChain: xID input rules, events, genesis fields and CLI in v0.7.6

A list of the smaller xID changes in v0.7.6 that a wallet, an indexer, a
contract or a node operator can notice. The larger ones have their own notes:
[identity limits, removal and transfers](epixchain_xid_identity_limits.md) and
[the RLN roster and the v0.7.6 upgrade handler](epixchain_xid_rln_roster_vrf_beacon.md),
[registration commitments, identity link proofs and new precompile methods](epixchain_xid_link_proof_name_commit.md).

## New reject rules

These calls worked before and fail now.

- **Owners must be 20-byte addresses.** `MsgRegisterName` with an `owner`,
  and `MsgTransferName` with a `new_owner`, that is not exactly 20 bytes long
  fails with `invalid address` ("a name owner address must be 20 bytes"). The
  owner index keeps 20 bytes, so a longer address was filed under another
  account. The precompile always passes 20-byte addresses and is not
  affected. A name that is already held by a longer address can still be
  transferred to a 20-byte one.
- **Strings must be valid UTF-8.** The precompile's `linkIdentity` (identity
  address and label), `updateProfile` (avatar and bio) and `setDNSRecord`
  (value) revert when a string is not valid UTF-8, with `ErrInvalidIdentity`,
  `ErrInvalidProfile` or `ErrInvalidDNSRecord` and a message that ends in
  "must be valid UTF-8". Such bytes were rewritten when the record was
  stored. Cosmos messages could never carry them. `unlinkIdentity` and
  `removeIdentity` still take any bytes, so an old record can be cleaned up.
- **DNS delete type.** `MsgDeleteDNSRecord` with a `record_type` above 65535
  fails with `ErrInvalidDNSRecord` ("record type ... is above the maximum of
  65535"). The record key keeps 16 bits, so such a value deleted the record
  of another type. Any type from 0 to 65535 that has a record can still be
  deleted. That includes type 0, which the precompile of v0.7.5 stored
  without a check.
- **Identity key clash.** Linking an identity address whose record key (8
  bytes of the address hash) is already used by another address fails with
  `ErrIdentityAlreadyLinked`. Before, it replaced the other address's record.
  Two real addresses are very unlikely to clash.
- **Name length params.** `MsgUpdateParams` and genesis refuse a
  `max_name_length` above 64, and with it a `min_name_length` above 64. A
  name is never longer than 64 characters, so a larger maximum had no effect
  and a larger minimum refused every registration.
- **Case in `MsgSetRlnCommitment`.** The name and TLD are now lowercased like
  in every other message, so `Alice.EPIX` finds `alice.epix`.

The rules are not gated by height. They apply from the block the new binary
starts at, like the identity limits.

## Changed behaviour

- **Transfers revoke identities.** See the Transfers section of the identity
  limits note.
- **`updateProfile` keeps metadata.** The precompile's
  `updateProfile(name, tld, avatar, bio)` replaced the whole profile, which
  erased the metadata entries a `MsgUpdateProfile` had stored. It now changes
  the avatar and the bio and keeps the metadata. `MsgUpdateProfile` still
  replaces the whole profile, metadata included. The CLI's `update-profile`
  sends no metadata, so it still clears it.
- **DELEGATECALL with empty calldata.** A contract that made a DELEGATECALL
  to the xID precompile (or any other precompile built on the same code)
  with empty calldata, or to an ERC20 token precompile with any calldata,
  made the whole transaction fail with code 111222 and cost the sender the
  full gas limit. The call now fails like any other bad sub-call: it returns
  0 to the calling contract, which continues.
- **Finality of a digest.** `finalized` in `QueryAttestations`, in the
  precompile's `getAttestations` and in `xid_attestation_submitted` counts a
  signed attestation only while its validator is bonded, and for no more
  than its current power. It can be `false` where it was `true` after
  validators left the bonded set or lost power.
- **Attestations survive a write that stores identical data.** A write that
  stores the same bytes again (the same profile, the same DNS value) leaves
  the digest as it is and no longer clears its attestations. Linking an
  identity that is already linked is not such a write: it sets `added_at` to
  the current height, so the digest changes and the attestations of the old
  digest are cleared. A write that changes the data in every block still
  keeps the current digest from being finalized, as before.
- **Query totals.** `RlnRoster` with `pagination.count_total=true` returns
  `total` 0: there is no stored roster counter, and counting walked the whole
  roster. Page with `next_key` until it is empty. `QueryStateSnapshot` takes
  the total from the stored name counter.
- **Reverse resolve gas.** The precompile's `reverseResolve` and
  `reverseResolveBech32` for an address without a primary name read one
  record of the owner index, not all of them. The name returned is the same.
  The gas no longer grows with the number of names the address owns.
- **Lookups by owner compare the full address.** `reverseResolveBech32`, the
  `ReverseResolve` query and the `GetNamesByOwner` query return a name only
  when its owner is exactly the address asked for. The owner index keeps 20
  bytes, so an address of another length used to get the names of the
  20-byte account that shares those bytes. A name that a longer address
  holds since an earlier binary is now listed under that address only, not
  under the 20-byte account.

## Events

### Cosmos events from precompile calls

A write through the precompile used to emit only its EVM log. It now also
emits the Cosmos events of the matching message, with the same attributes:

| Precompile method | Cosmos events |
|---|---|
| `updateProfile` | `xid_profile_updated` |
| `setDNSRecord` | `xid_dns_record_set` |
| `deleteDNSRecord` | `xid_dns_record_deleted` |
| `linkIdentity` | `xid_identity_linked`, `xid_content_root_updated` |
| `unlinkIdentity` | `xid_identity_unlinked`, `xid_content_root_updated` |
| `removeIdentity` | `xid_identity_removed` |
| `setPrimaryName` | `xid_primary_name_set` |
| `attestStateDigest` | `xid_attestation_submitted` |

`xid_identity_unlinked` and `xid_identity_removed` carry the identity address
as it is stored. For a record that was linked before v0.7.6 with bytes that
are not valid UTF-8, that is the rewritten address, not the raw bytes of the
call.

`register` and `transferName` already emitted theirs. An indexer that reads
both the EVM logs and the Cosmos events of one transaction now sees a
precompile write twice and should count it once.

The event of `attestStateDigest` reports the attestation count and the
finality of the digest. Both are read outside the transaction's gas meter, so
the gas of the call does not grow with the number of validators that have
attested the digest.

### Primary name changes

A name's first registration, and a transfer, change primary names without a
`setPrimaryName` call. These changes are now reported, on both paths:

- `register` and `MsgRegisterName`: when the name becomes the owner's primary
  name (they had none), `xid_primary_name_set` is emitted and the precompile
  logs `PrimaryNameSet(owner, name, tld)` after `NameRegistered`.
- `transferName` and `MsgTransferName`: when the name was the sender's
  primary name, it is cleared. This is reported as `xid_primary_name_set`
  with an empty `name` and `tld` and the sender as `owner`, and as
  `PrimaryNameSet(sender, "", "")`. When the name becomes the receiver's
  primary name (they had none), the event and the log are emitted for the
  receiver with the name. In a `transferName` receipt they come last, after
  `NameTransferred`, the `IdentityUnlinked` logs and `ContentRootUpdated`.

A client that follows `PrimaryNameSet` must read an empty name and TLD as
"this account has no primary name now". That is also what `getPrimaryName`
returns for the account.

### New attributes

No attribute was renamed or removed.

- `xid_dns_record_set` gains `record_type` and `ttl`.
- `xid_dns_record_deleted` gains `record_type`.
- `xid_identity_linked` gains `rln_commitment`: the commitment the identity
  holds after the link, empty for none.
- `xid_rln_commitment_set` gains `previous_commitment`, empty for none.

### RLN commitment changes

`xid_rln_commitment_set` was only emitted for `MsgSetRlnCommitment`. It is
now emitted for every change of an identity's commitment:

- a link with a commitment, on either path
- a re-link that carries another commitment or none (`commitment` is empty
  when it was cleared)
- an unlink, or a transfer of the name, of an identity that held one
  (`commitment` is empty, `previous_commitment` is the released one)

A link or unlink of an identity that has no commitment before and after does
not emit it. The EVM logs are unchanged: `IdentityLinked` and
`IdentityUnlinked` do not carry the commitment.

## Genesis

- **New fields.** The xID genesis state gains `primary_names`,
  `total_fees_burned`, `tld_fees_burned` and `removed_identities`. An export
  now carries the primary name of every owner, the burned fee totals and the
  addresses of removed identities, which were lost in an export and import
  before. A genesis file without the fields imports as before: no primary
  names, zero totals, no removed identities. `epixd init` writes the three
  lists as empty arrays.
- **Owner counts.** The per-owner name count is now added up in the order of
  the `names` list. It was written from a Go map, in an order that could
  differ between nodes when two owner strings shared one count key.
- **Stricter validation.** `epixd genesis validate` and `InitChain` now
  refuse a genesis file with any of these: a TLD or name that is not
  lowercase or not valid, a price tier without a price or a price of zero,
  tiers that are not in ascending order, an owner that does not decode or is
  not in lowercase bech32 form, a DNS record type above 65535 or used twice
  on one name, an identity address used twice, a bad RLN commitment or one
  shared by two active identities, a primary name its owner does not own, and
  burned fees for a TLD that does not exist. A file that the chain itself
  exported passes.

## CLI

- `epixd query xid names-by-owner [address]` takes the pagination flags. The
  server returns 10 names per page. Pass `pagination.next_key` of the output
  to `--page-key`, or use `--page`. A `--limit` of 0 or above 10 is read as
  10, so `--page` counts in pages the server really returns.
- New query commands: `all-names`, `stats`, `identities [name] [tld]`,
  `reverse-identity [address]`, `rln-roster`, `state-digest`,
  `attestations [digest]`, `state-snapshot` and
  `resolve-with-proof [name] [tld]`.
- New tx commands: `set-primary-name [name] [tld]` and
  `set-rln-commitment [name] [tld] [address] [commitment]`.
- `link-identity` gains `--rln-commitment`. A re-link without it clears the
  commitment the identity holds.
- The `set-dns` help lists the record types.

## DNS record type numbers

The comment on `DNSRecord.record_type` in `proto/xid/v1/xid.proto`, and in
client code generated from it, said `2=AAAA`. That was wrong. The chain uses
the IANA numbers and has not changed:

| Number | Type |
|---|---|
| 1 | A |
| 2 | NS |
| 5 | CNAME |
| 15 | MX |
| 16 | TXT |
| 28 | AAAA |
| 33 | SRV |
| 65280 | EpixNet (linked identity discovery) |

A record that was written as type 2 with an IPv6 address is stored as an NS
record. Delete it and set type 28.
