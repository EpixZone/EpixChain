package keeper

import (
	"context"
	"encoding/hex"
	"encoding/json"

	"github.com/cosmos/evm/x/xid/types"

	errorsmod "cosmossdk.io/errors"

	prefix "github.com/cosmos/cosmos-sdk/store/v2/prefix"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
)

const maxPageSize uint64 = 10

var _ types.QueryServer = Keeper{}

// ResolveName resolves a name.tld to its name record
func (k Keeper) ResolveName(goCtx context.Context, req *types.QueryResolveNameRequest) (*types.QueryResolveNameResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(req.Name), types.NormalizeTLD(req.Tld)

	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}

	return &types.QueryResolveNameResponse{Record: &record}, nil
}

// ReverseResolve finds the primary name for an address
func (k Keeper) ReverseResolve(goCtx context.Context, req *types.QueryReverseResolveRequest) (*types.QueryReverseResolveResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	addr, err := sdk.AccAddressFromBech32(req.Address)
	if err != nil {
		return nil, err
	}

	// Check if the owner has an explicit primary name set
	if pTld, pName, found := k.GetPrimaryNameEntry(ctx, addr); found {
		// Verify the name still exists and is still owned by this address
		if record, exists := k.GetNameRecord(ctx, pTld, pName); exists && record.Owner == addr.String() {
			return &types.QueryReverseResolveResponse{PrimaryName: &record}, nil
		}
		// Stale primary — clean it up
		k.DeletePrimaryNameEntry(ctx, addr)
	}

	// Fall back to first name from owner index. Only that one record is
	// read, however many names the address holds.
	first, found := k.GetFirstNameByOwnerAddr(ctx, addr)
	if !found {
		return &types.QueryReverseResolveResponse{}, nil
	}

	return &types.QueryReverseResolveResponse{PrimaryName: &first}, nil
}

// GetProfile returns the profile for a name
func (k Keeper) GetProfile(goCtx context.Context, req *types.QueryGetProfileRequest) (*types.QueryGetProfileResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(req.Name), types.NormalizeTLD(req.Tld)

	// Verify name exists
	if !k.HasNameRecord(ctx, tld, name) {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}

	profile, found := k.GetProfileRecord(ctx, tld, name)
	if !found {
		return &types.QueryGetProfileResponse{}, nil
	}

	return &types.QueryGetProfileResponse{Profile: &profile}, nil
}

// GetDNSRecords returns all DNS records for a name
func (k Keeper) GetDNSRecords(goCtx context.Context, req *types.QueryGetDNSRecordsRequest) (*types.QueryGetDNSRecordsResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(req.Name), types.NormalizeTLD(req.Tld)

	// Verify name exists
	if !k.HasNameRecord(ctx, tld, name) {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}

	records := k.GetAllDNSRecords(ctx, tld, name)
	return &types.QueryGetDNSRecordsResponse{Records: records}, nil
}

// GetTLD returns the configuration for a TLD
func (k Keeper) GetTLD(goCtx context.Context, req *types.QueryGetTLDRequest) (*types.QueryGetTLDResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidTLD, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	config, found := k.GetTLDConfig(ctx, types.NormalizeTLD(req.Tld))
	if !found {
		return nil, errorsmod.Wrapf(types.ErrTLDNotFound, "TLD %q not found", req.Tld)
	}

	return &types.QueryGetTLDResponse{TldConfig: &config}, nil
}

// ListTLDs returns all registered TLDs
func (k Keeper) ListTLDs(goCtx context.Context, _ *types.QueryListTLDsRequest) (*types.QueryListTLDsResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	tlds := k.GetAllTLDs(ctx)
	return &types.QueryListTLDsResponse{Tlds: tlds}, nil
}

// GetNamesByOwner returns names owned by an address with pagination
func (k Keeper) GetNamesByOwner(goCtx context.Context, req *types.QueryGetNamesByOwnerRequest) (*types.QueryGetNamesByOwnerResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	addr, err := sdk.AccAddressFromBech32(req.Owner)
	if err != nil {
		return nil, err
	}

	pageReq := req.Pagination
	if pageReq == nil {
		pageReq = &query.PageRequest{Limit: maxPageSize}
	} else if pageReq.Limit == 0 || pageReq.Limit > maxPageSize {
		pageReq.Limit = maxPageSize
	}

	// Disable CountTotal in Paginate — we use a stored counter instead
	wantTotal := pageReq.CountTotal
	pageReq.CountTotal = false

	names, pageRes, err := k.GetNamesByOwnerPaginated(ctx, addr, pageReq)
	if err != nil {
		return nil, err
	}

	// Supply the total from the O(1) stored counter
	if wantTotal {
		pageRes.Total = k.GetOwnerCount(ctx, addr)
	}

	return &types.QueryGetNamesByOwnerResponse{Names: names, Pagination: pageRes}, nil
}

// ListAllNames returns a paginated list of all registered names
func (k Keeper) ListAllNames(goCtx context.Context, req *types.QueryListAllNamesRequest) (*types.QueryListAllNamesResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	pageReq := req.Pagination
	if pageReq == nil {
		pageReq = &query.PageRequest{Limit: maxPageSize}
	} else if pageReq.Limit == 0 || pageReq.Limit > maxPageSize {
		pageReq.Limit = maxPageSize
	}

	// Disable CountTotal in Paginate — we use a stored counter instead
	wantTotal := pageReq.CountTotal
	pageReq.CountTotal = false

	names, pageRes, err := k.GetAllNamesPaginated(ctx, pageReq)
	if err != nil {
		return nil, err
	}

	// Supply the total from the O(1) stored counter
	if wantTotal {
		pageRes.Total = k.GetGlobalNameCount(ctx)
	}

	return &types.QueryListAllNamesResponse{Names: names, Pagination: pageRes}, nil
}

// RlnRoster lists the RLN roster: every active linked identity's commitment,
// in commitment order, paginated like ListAllNames. There is no stored count
// of roster entries, and counting them would walk the whole roster on every
// request, so count_total is not honored: pagination.total stays 0. Page
// through the roster with next_key.
func (k Keeper) RlnRoster(goCtx context.Context, req *types.QueryRlnRosterRequest) (*types.QueryRlnRosterResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidRlnCommitment, "empty request")
	}
	ctx := sdk.UnwrapSDKContext(goCtx)
	pageReq := req.Pagination
	if pageReq == nil {
		pageReq = &query.PageRequest{Limit: maxPageSize}
	} else if pageReq.Limit == 0 || pageReq.Limit > maxPageSize {
		pageReq.Limit = maxPageSize
	}
	pageReq.CountTotal = false
	store := prefix.NewStore(ctx.KVStore(k.storeKey), types.RlnCommitmentPrefix())
	var entries []types.RlnRosterEntry
	pageRes, err := query.Paginate(store, pageReq, func(key, value []byte) error {
		var holder rlnCommitmentEntry
		if err := json.Unmarshal(value, &holder); err != nil {
			return nil // skip malformed entries
		}
		entries = append(entries, types.RlnRosterEntry{
			Commitment: string(key),
			Name:       holder.Name,
			Tld:        holder.Tld,
			Address:    holder.Address,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &types.QueryRlnRosterResponse{Entries: entries, Pagination: pageRes}, nil
}

// Params returns the module parameters
func (k Keeper) Params(goCtx context.Context, _ *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	params := k.GetParams(ctx)
	return &types.QueryParamsResponse{Params: params}, nil
}

// GetRegistrationFee returns the fee for a given name and TLD
func (k Keeper) GetRegistrationFee(goCtx context.Context, req *types.QueryGetRegistrationFeeRequest) (*types.QueryGetRegistrationFeeResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(req.Name), types.NormalizeTLD(req.Tld)

	fee, err := k.CalculateRegistrationFee(ctx, tld, name)
	if err != nil {
		return nil, err
	}

	return &types.QueryGetRegistrationFeeResponse{Fee: fee.Amount}, nil
}

// GetLinkedIdentities returns all linked identities for a name
func (k Keeper) GetLinkedIdentities(goCtx context.Context, req *types.QueryGetLinkedIdentitiesRequest) (*types.QueryGetLinkedIdentitiesResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(req.Name), types.NormalizeTLD(req.Tld)

	// Verify name exists
	if !k.HasNameRecord(ctx, tld, name) {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}

	identities := k.GetAllLinkedIdentities(ctx, tld, name)
	return &types.QueryGetLinkedIdentitiesResponse{Identities: identities}, nil
}

// QueryStateDigest returns the current xID state digest
func (k Keeper) QueryStateDigest(goCtx context.Context, _ *types.QueryStateDigestRequest) (*types.QueryStateDigestResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	digest, found := k.GetStateDigest(ctx)
	if !found {
		return &types.QueryStateDigestResponse{}, nil
	}

	return &types.QueryStateDigestResponse{
		Digest:   digest.Digest,
		Height:   digest.Height,
		NumNames: digest.NumNames,
	}, nil
}

// QueryAttestations returns attestations for a given digest
func (k Keeper) QueryAttestations(goCtx context.Context, req *types.QueryAttestationsRequest) (*types.QueryAttestationsResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidAttestation, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	// If no digest specified, use the current one
	digest := req.Digest
	if digest == "" {
		sd, found := k.GetStateDigest(ctx)
		if !found {
			return &types.QueryAttestationsResponse{}, nil
		}
		digest = sd.Digest
	}

	attestations := k.GetAttestations(ctx, digest)
	finalized := k.IsDigestFinalized(ctx, digest)

	// Prefer the SIGNED (height, block_time) the attestations actually cover, so
	// the client reconstructs the exact sign-bytes the validators signed. Falls
	// back to the current StateDigest for the pre-vote-extension (legacy) path.
	// total_voting_power is the finality denominator clients verify signed power
	// against.
	var blockTime int64
	var height uint64
	if bt, ok := k.GetDigestBlockTime(ctx, digest); ok {
		blockTime = bt
		height = NewestSignedHeight(attestations)
	} else if sd, found := k.GetStateDigest(ctx); found && sd.Digest == digest {
		blockTime = sd.BlockTime
		height = sd.Height
	}

	return &types.QueryAttestationsResponse{
		Attestations:     attestations,
		Finalized:        finalized,
		BlockTime:        blockTime,
		TotalVotingPower: k.totalBondedPower(ctx),
		Height:           height,
	}, nil
}

// NewestSignedHeight returns the newest height among the signed attestations
// of a digest: the height the canonical block_time belongs to.
//
// The same digest is signed again in every block, and each validator's entry
// is overwritten as it signs. A validator that stops signing (offline, jailed,
// unbonded) leaves its last entry behind at an older height, so the entries do
// not all share one height. A client rebuilds the sign bytes from the height
// returned with them: with the height of a left-behind entry, the current
// signatures of every other validator fail to verify.
func NewestSignedHeight(attestations []types.Attestation) uint64 {
	var height uint64
	for _, att := range attestations {
		if att.VotingPower > 0 && att.Height > height {
			height = att.Height
		}
	}
	return height
}

// QueryStateSnapshot returns a paginated snapshot of all domain data
func (k Keeper) QueryStateSnapshot(goCtx context.Context, req *types.QueryStateSnapshotRequest) (*types.QueryStateSnapshotResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	pageReq := req.Pagination
	if pageReq == nil {
		pageReq = &query.PageRequest{Limit: maxPageSize}
	} else if pageReq.Limit == 0 || pageReq.Limit > maxPageSize {
		pageReq.Limit = maxPageSize
	}

	// Disable CountTotal in Paginate, which would walk every name to count
	// them. The stored counter gives the total instead, as in ListAllNames.
	wantTotal := pageReq.CountTotal
	pageReq.CountTotal = false

	names, pageRes, err := k.GetAllNamesPaginated(ctx, pageReq)
	if err != nil {
		return nil, err
	}
	if wantTotal {
		pageRes.Total = k.GetGlobalNameCount(ctx)
	}

	var domains []types.DomainSnapshot
	for _, record := range names {
		snap := types.DomainSnapshot{
			Record: record,
		}

		if profile, found := k.GetProfileRecord(ctx, record.Tld, record.Name); found {
			snap.Profile = &profile
		}

		dns := k.GetAllDNSRecords(ctx, record.Tld, record.Name)
		if len(dns) > 0 {
			snap.DnsRecords = dns
		}

		identities := k.GetAllLinkedIdentities(ctx, record.Tld, record.Name)
		if len(identities) > 0 {
			snap.Identities = identities
		}

		if cr, found := k.GetContentRoot(ctx, record.Tld, record.Name); found && cr.Root != "" {
			snap.ContentRoot = cr.Root
		}

		domains = append(domains, snap)
	}

	digest, _ := k.GetStateDigest(ctx)

	return &types.QueryStateSnapshotResponse{
		Domains:    domains,
		Digest:     digest.Digest,
		Height:     digest.Height,
		Pagination: pageRes,
	}, nil
}

// ResolveWithProof resolves a name and returns its full data with a Merkle inclusion proof
func (k Keeper) ResolveWithProof(goCtx context.Context, req *types.QueryResolveWithProofRequest) (*types.QueryResolveWithProofResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(req.Name), types.NormalizeTLD(req.Tld)

	// Verify name exists
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}

	// Build the domain snapshot
	snap := types.DomainSnapshot{
		Record: record,
	}

	if profile, found := k.GetProfileRecord(ctx, tld, name); found {
		snap.Profile = &profile
	}

	dns := k.GetAllDNSRecords(ctx, tld, name)
	if len(dns) > 0 {
		snap.DnsRecords = dns
	}

	identities := k.GetAllLinkedIdentities(ctx, tld, name)
	if len(identities) > 0 {
		snap.Identities = identities
	}

	if cr, found := k.GetContentRoot(ctx, tld, name); found && cr.Root != "" {
		snap.ContentRoot = cr.Root
	}

	// Generate Merkle proof
	proof, err := k.GenerateProof(ctx, tld, name)
	if err != nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, err.Error())
	}

	// Get the current attested state digest
	digest, _ := k.GetStateDigest(ctx)

	return &types.QueryResolveWithProofResponse{
		Domain: snap,
		Proof: types.MerkleProof{
			LeafIndex: proof.LeafIndex,
			LeafHash:  proof.LeafHash,
			Siblings:  proof.Siblings,
			Root:      proof.Root,
		},
		Root:   digest.Digest,
		Height: digest.Height,
		// The exact canonical bytes hashed to proof.LeafHash, so the client binds
		// the returned data to the proven leaf instead of trusting the payload.
		LeafPreimage: hex.EncodeToString(k.computeLeafPreimage(ctx, tld, name)),
	}, nil
}

// ReverseResolveByIdentity finds the xID name associated with a linked identity address
func (k Keeper) ReverseResolveByIdentity(goCtx context.Context, req *types.QueryReverseResolveByIdentityRequest) (*types.QueryReverseResolveByIdentityResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(types.ErrInvalidName, "empty request")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	tld, name, found := k.GetLinkedIdentityOwner(ctx, req.Address)
	if !found {
		return &types.QueryReverseResolveByIdentityResponse{}, nil
	}

	record, recordFound := k.GetNameRecord(ctx, tld, name)
	if !recordFound {
		return &types.QueryReverseResolveByIdentityResponse{}, nil
	}

	// The reverse index entry outlives a removed identity record, so it binds
	// the address to the name. Only report the name while the record exists.
	identity, identityFound := k.GetLinkedIdentityEntry(ctx, tld, name, req.Address)
	if !identityFound {
		return &types.QueryReverseResolveByIdentityResponse{}, nil
	}

	return &types.QueryReverseResolveByIdentityResponse{NameRecord: &record, Identity: &identity}, nil
}

// GetStats returns xID module statistics
func (k Keeper) GetStats(goCtx context.Context, _ *types.QueryGetStatsRequest) (*types.QueryGetStatsResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	tlds := k.GetAllTLDs(ctx)
	var tldStats []types.TLDStats
	for _, tld := range tlds {
		tldStats = append(tldStats, types.TLDStats{
			Tld:        tld.Tld,
			NameCount:  k.GetTLDNameCount(ctx, tld.Tld),
			FeesBurned: k.GetTLDFeesBurned(ctx, tld.Tld).String(),
			Enabled:    tld.Enabled,
		})
	}

	return &types.QueryGetStatsResponse{
		TotalNames:      k.GetGlobalNameCount(ctx),
		TotalFeesBurned: k.GetGlobalFeesBurned(ctx).String(),
		TldStats:        tldStats,
	}, nil
}
