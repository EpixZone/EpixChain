package keeper

import (
	"fmt"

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

// EmitDNSRecordSetEvent reports that a DNS record of the name was stored.
func (k Keeper) EmitDNSRecordSetEvent(ctx sdk.Context, tld, name, value string) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_dns_record_set",
		sdk.NewAttribute("name", name+"."+tld),
		sdk.NewAttribute("value", value),
	))
}

// EmitDNSRecordDeletedEvent reports that a DNS record of the name was deleted.
func (k Keeper) EmitDNSRecordDeletedEvent(ctx sdk.Context, tld, name string) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_dns_record_deleted",
		sdk.NewAttribute("name", name+"."+tld),
	))
}

// EmitIdentityLinkedEvents reports a linked identity and the content root
// that results from it.
func (k Keeper) EmitIdentityLinkedEvents(ctx sdk.Context, tld, name, address, label, contentRoot string) {
	ctx.EventManager().EmitEvents(sdk.Events{
		sdk.NewEvent(
			"xid_identity_linked",
			sdk.NewAttribute("name", name+"."+tld),
			sdk.NewAttribute("address", address),
			sdk.NewAttribute("label", label),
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

// emitAttestationSubmitted reports a stored attestation with the count and
// the finality of its digest after it.
func (k Keeper) emitAttestationSubmitted(ctx sdk.Context, validator, digest string) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_attestation_submitted",
		sdk.NewAttribute("validator", validator),
		sdk.NewAttribute("digest", digest),
		sdk.NewAttribute("count", fmt.Sprintf("%d", k.GetAttestationCount(ctx, digest))),
		sdk.NewAttribute("finalized", fmt.Sprintf("%t", k.IsDigestFinalized(ctx, digest))),
	))
}
