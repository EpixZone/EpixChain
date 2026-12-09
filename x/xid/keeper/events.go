package keeper

import (
	"fmt"
	"strconv"

	"github.com/cosmos/evm/x/xid/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// The Cosmos events of the xID writes. The Msg server and the xID precompile
// both emit them through these functions, so a write reports the same events
// whichever way it came in.

// EmitProfileUpdatedEvent reports that the owner replaced the name's profile.
func (k Keeper) EmitProfileUpdatedEvent(ctx sdk.Context, tld, name, owner string) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_profile_updated",
		sdk.NewAttribute("name", name),
		sdk.NewAttribute("tld", tld),
		sdk.NewAttribute("owner", owner),
	))
}

// EmitDNSRecordSetEvent reports that a DNS record of the name was stored. A
// name holds one record per type, so the type says which one.
func (k Keeper) EmitDNSRecordSetEvent(ctx sdk.Context, tld, name string, record types.DNSRecord) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_dns_record_set",
		sdk.NewAttribute("name", name+"."+tld),
		sdk.NewAttribute("value", record.Value),
		sdk.NewAttribute("record_type", strconv.FormatUint(uint64(record.RecordType), 10)),
		sdk.NewAttribute("ttl", strconv.FormatUint(uint64(record.Ttl), 10)),
	))
}

// EmitDNSRecordDeletedEvent reports which DNS record of the name was deleted.
func (k Keeper) EmitDNSRecordDeletedEvent(ctx sdk.Context, tld, name string, recordType uint32) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_dns_record_deleted",
		sdk.NewAttribute("name", name+"."+tld),
		sdk.NewAttribute("record_type", strconv.FormatUint(uint64(recordType), 10)),
	))
}

// EmitIdentityLinkedEvents reports a linked identity, with the RLN
// commitment it holds after the link (empty for none), and the content root
// that results from it.
func (k Keeper) EmitIdentityLinkedEvents(ctx sdk.Context, tld, name string, identity types.LinkedIdentity, contentRoot string) {
	ctx.EventManager().EmitEvents(sdk.Events{
		sdk.NewEvent(
			"xid_identity_linked",
			sdk.NewAttribute("name", name+"."+tld),
			sdk.NewAttribute("address", identity.Address),
			sdk.NewAttribute("label", identity.Label),
			sdk.NewAttribute("rln_commitment", identity.RlnCommitment),
		),
		contentRootUpdatedEvent(tld, name, contentRoot),
	})
}

// EmitIdentitiesUnlinkedEvents reports each revoked identity and the content
// root that results from revoking them.
func (k Keeper) EmitIdentitiesUnlinkedEvents(ctx sdk.Context, tld, name string, addresses []string, contentRoot string) {
	events := make(sdk.Events, 0, len(addresses)+1)
	for _, address := range addresses {
		events = append(events, sdk.NewEvent(
			"xid_identity_unlinked",
			sdk.NewAttribute("name", name+"."+tld),
			sdk.NewAttribute("address", address),
		))
	}
	events = append(events, contentRootUpdatedEvent(tld, name, contentRoot))
	ctx.EventManager().EmitEvents(events)
}

func contentRootUpdatedEvent(tld, name, contentRoot string) sdk.Event {
	return sdk.NewEvent(
		"xid_content_root_updated",
		sdk.NewAttribute("name", name+"."+tld),
		sdk.NewAttribute("root", contentRoot),
	)
}

// EmitPrimaryNameSetEvent reports the owner's new primary name. An empty name
// and TLD mean that the owner no longer has one.
func (k Keeper) EmitPrimaryNameSetEvent(ctx sdk.Context, owner sdk.AccAddress, tld, name string) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_primary_name_set",
		sdk.NewAttribute("name", name),
		sdk.NewAttribute("tld", tld),
		sdk.NewAttribute("owner", owner.String()),
	))
}

// emitRlnCommitmentSet reports the RLN commitment an identity holds from now
// on (empty for none) and the one it held before. It is emitted for every way
// a commitment changes: MsgSetRlnCommitment, a link or re-link, and the
// revocation of the identity by an unlink or a transfer. Following this one
// event is enough to keep a copy of the roster.
func emitRlnCommitmentSet(ctx sdk.Context, tld, name, address, commitment, previous string) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_rln_commitment_set",
		sdk.NewAttribute("name", name+"."+tld),
		sdk.NewAttribute("address", address),
		sdk.NewAttribute("commitment", commitment),
		sdk.NewAttribute("previous_commitment", previous),
	))
}

// emitAttestationSubmitted reports a stored attestation with the count and
// the finality of its digest after it.
//
// The two values are read for the event only, outside the transaction's gas
// meter. The cost of reading them depends on how many validators have
// attested the digest, which a gas estimate made a block earlier cannot see:
// right after a digest change the next blocks add about two entries per
// validator. The work is bounded: it runs once per stored attestation, which
// only a bonded validator that has not attested the digest can submit.
func (k Keeper) emitAttestationSubmitted(ctx sdk.Context, validator, digest string) {
	unmetered := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	count := k.GetAttestationCount(unmetered, digest)
	finalized := k.IsDigestFinalized(unmetered, digest)
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_attestation_submitted",
		sdk.NewAttribute("validator", validator),
		sdk.NewAttribute("digest", digest),
		sdk.NewAttribute("count", fmt.Sprintf("%d", count)),
		sdk.NewAttribute("finalized", fmt.Sprintf("%t", finalized)),
	))
}
