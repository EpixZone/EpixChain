package evmd

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"sort"

	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cometbft/cometbft/crypto"
	"github.com/cometbft/cometbft/crypto/tmhash"
	"github.com/cometbft/cometbft/libs/protoio"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	vrftypes "github.com/cosmos/evm/x/vrf/types"
	xidtypes "github.com/cosmos/evm/x/xid/types"
)

// registerAttestationHandlers wires the ABCI++ vote-extension handlers for xID
// digest attestation. MUST be called AFTER configureEVMMempool (it wraps the EVM
// mempool's PrepareProposal). No separate attest key and no per-validator
// registration are needed: every validator's ExtendVote payload is signed by its
// CONSENSUS key by CometBFT (the ExtensionSignature), so validators only upgrade.
// The client verifies that signature against the pinned consensus validator set.
func (app *EVMD) registerAttestationHandlers() {
	app.SetExtendVoteHandler(app.extendVoteHandler())
	app.SetVerifyVoteExtensionHandler(app.verifyVoteExtensionHandler())
	app.SetPrepareProposal(app.prepareProposalWithVoteExts())
	app.SetProcessProposal(app.processProposalWithVoteExts())
}

const (
	// maxVoteExtensionBytes bounds one validator's vote extension. An honest
	// extension is under 250 bytes (a 64 character digest, a 64 character
	// beacon, a 32 byte validator set hash and three integers).
	maxVoteExtensionBytes = 1024
	// maxExtensionSignatureBytes bounds the signature CometBFT attaches to a
	// vote extension (64 bytes for ed25519 and secp256k1).
	maxExtensionSignatureBytes = 128
	// injectedVoteOverheadBytes is the room allowed per vote for everything
	// that is not the extension or its signature (address, power, flags and
	// protobuf framing).
	injectedVoteOverheadBytes = 64
)

// maxInjectedCommitBytes is the largest tx[0] an honest proposer can build for
// a commit with the given number of votes.
func maxInjectedCommitBytes(votes int) int {
	return 16 + votes*(maxVoteExtensionBytes+maxExtensionSignatureBytes+injectedVoteOverheadBytes)
}

// extendVoteHandler returns the current xID state digest (+ height/block_time for
// freshness) as the vote-extension payload. It does NOT sign — CometBFT signs the
// whole vote extension with the validator's consensus key.
func (app *EVMD) extendVoteHandler() sdk.ExtendVoteHandler {
	return func(ctx sdk.Context, req *abci.RequestExtendVote) (*abci.ResponseExtendVote, error) {
		empty := &abci.ResponseExtendVote{VoteExtension: []byte{}}
		sd, found := app.XIDKeeper.GetStateDigest(ctx)
		if !found || sd.Digest == "" {
			return empty, nil
		}
		ext := xidtypes.AttestationVoteExtension{
			Height:    uint64(req.Height),
			BlockTime: req.Time.Unix(),
			Digest:    sd.Digest,
		}
		// The latest VRF beacon rides along, signed with the rest of the
		// extension by CometBFT, so a light client can prove a beacon from the
		// extensions the next block carries. Not while x/vrf is disabled: the
		// stored latest beacon is then an old one and must not be attested as
		// current.
		if beacon, found := app.VRFKeeper.GetLatestBeacon(ctx); found && app.VRFKeeper.GetParams(ctx).Enabled {
			ext.VrfBeacon = beacon.Beacon
			ext.VrfBeaconHeight = beacon.Height
		}
		// The hash of the next height's validator set, exactly as the header of
		// the block being voted on commits to it. Every correct validator voting
		// at this height holds the same value (CometBFT rejects a block whose
		// header carries another one), so a client that trusts one validator set
		// can follow the set as it changes from these signed extensions.
		ext.NextValidatorsHash = req.NextValidatorsHash
		bz, err := ext.Marshal()
		if err != nil || len(bz) > maxVoteExtensionBytes {
			return empty, nil
		}
		return &abci.ResponseExtendVote{VoteExtension: bz}, nil
	}
}

// verifyVoteExtensionHandler rejects a malformed extension, or one whose digest
// isn't the current one / height isn't this vote's. Deterministic (reads only
// committed state + the request). The signature itself is verified by CometBFT.
func (app *EVMD) verifyVoteExtensionHandler() sdk.VerifyVoteExtensionHandler {
	accept := &abci.ResponseVerifyVoteExtension{Status: abci.ResponseVerifyVoteExtension_ACCEPT}
	reject := &abci.ResponseVerifyVoteExtension{Status: abci.ResponseVerifyVoteExtension_REJECT}
	return func(ctx sdk.Context, req *abci.RequestVerifyVoteExtension) (*abci.ResponseVerifyVoteExtension, error) {
		if len(req.VoteExtension) == 0 {
			return accept, nil
		}
		if len(req.VoteExtension) > maxVoteExtensionBytes {
			return reject, nil
		}
		var ext xidtypes.AttestationVoteExtension
		if err := ext.Unmarshal(req.VoteExtension); err != nil {
			return reject, nil
		}
		if ext.Height != uint64(req.Height) {
			return reject, nil
		}
		if sd, found := app.XIDKeeper.GetStateDigest(ctx); !found || ext.Digest != sd.Digest {
			return reject, nil
		}
		// A beacon, when present, must be this chain's latest one. An
		// extension without one (a validator on an older binary) is still
		// accepted, so a rolling upgrade keeps every vote.
		latest, found := app.VRFKeeper.GetLatestBeacon(ctx)
		if !vrfBeaconAcceptable(ext, latest, found) {
			return reject, nil
		}
		if !nextValidatorsHashAcceptable(ext) {
			return reject, nil
		}
		return accept, nil
	}
}

// vrfBeaconAcceptable reports whether an extension's VRF beacon may be
// accepted: absent (a validator on an older binary, or x/vrf disabled), or
// exactly the chain's latest beacon and its height.
func vrfBeaconAcceptable(ext xidtypes.AttestationVoteExtension, latest vrftypes.RandomBeacon, found bool) bool {
	if ext.VrfBeacon == "" && ext.VrfBeaconHeight == 0 {
		return true
	}
	return found && ext.VrfBeacon == latest.Beacon && ext.VrfBeaconHeight == latest.Height
}

// nextValidatorsHashAcceptable reports whether an extension's validator set
// hash is well formed: absent (a validator on an older binary) or 32 bytes.
// The value itself is NOT compared here: VerifyVoteExtension is not given the
// header, and deriving the hash from staking state would turn any mismatch
// with CometBFT's own computation into rejected precommits. A client counts
// the voting power behind each value instead, so a wrong value from a faulty
// validator is simply outvoted.
func nextValidatorsHashAcceptable(ext xidtypes.AttestationVoteExtension) bool {
	return len(ext.NextValidatorsHash) == 0 || len(ext.NextValidatorsHash) == tmhash.Size
}

// prepareProposalWithVoteExts wraps the EVM mempool's PrepareProposal, prepending
// the previous height's ExtendedCommitInfo as tx[0] whenever that commit has
// votes. baseapp skips it during execution (not an sdk.Tx); PreBlocker consumes
// it and processProposalWithVoteExts checks it.
func (app *EVMD) prepareProposalWithVoteExts() sdk.PrepareProposalHandler {
	return func(ctx sdk.Context, req *abci.RequestPrepareProposal) (*abci.ResponsePrepareProposal, error) {
		var injected [][]byte
		if len(req.LocalLastCommit.Votes) > 0 {
			bounded := boundedExtendedCommit(req.LocalLastCommit)
			if bz, err := bounded.Marshal(); err == nil {
				injected = [][]byte{bz}
			}
		}
		maxTxBytes := req.MaxTxBytes
		if len(injected) > 0 {
			maxTxBytes -= int64(len(injected[0])) + 8
			if maxTxBytes < 0 {
				maxTxBytes = 0
			}
		}
		inner := app.evmPrepareProposal
		if inner == nil {
			// No app-side mempool: CometBFT already picked req.Txs to fill
			// MaxTxBytes, so drop from the end what the injected commit
			// pushed out. A block over the limit is one CometBFT refuses to
			// propose.
			return &abci.ResponsePrepareProposal{Txs: append(injected, txsWithinBytes(req.Txs, maxTxBytes)...)}, nil
		}
		reqCopy := *req
		reqCopy.MaxTxBytes = maxTxBytes
		resp, err := inner(ctx, &reqCopy)
		if err != nil {
			return nil, err
		}
		return &abci.ResponsePrepareProposal{Txs: append(injected, resp.Txs...)}, nil
	}
}

// boundedExtendedCommit returns the commit to inject, with any oversized vote
// extension blanked. CometBFT does not run VerifyVoteExtension on every vote a
// proposer holds (a precommit that arrives after the height was decided, or a
// commit fetched while catching up, skips it), so a faulty validator's
// oversized extension can reach an honest proposer's last commit. Blanking it
// keeps the proposal within what processProposalWithVoteExts accepts; that
// validator's attestation is simply not recorded.
func boundedExtendedCommit(ec abci.ExtendedCommitInfo) abci.ExtendedCommitInfo {
	out := abci.ExtendedCommitInfo{Round: ec.Round, Votes: make([]abci.ExtendedVoteInfo, len(ec.Votes))}
	copy(out.Votes, ec.Votes)
	for i := range out.Votes {
		if len(out.Votes[i].VoteExtension) > maxVoteExtensionBytes ||
			len(out.Votes[i].ExtensionSignature) > maxExtensionSignatureBytes {
			out.Votes[i].VoteExtension = nil
			out.Votes[i].ExtensionSignature = nil
		}
	}
	return out
}

// txsWithinBytes returns the longest prefix of txs whose total size, counted
// the way CometBFT counts block data (each tx plus its protobuf framing), is
// at most maxBytes.
func txsWithinBytes(txs [][]byte, maxBytes int64) [][]byte {
	var total int64
	for i, tx := range txs {
		total += int64(len(tx)) + 8
		if total > maxBytes {
			return txs[:i]
		}
	}
	return txs
}

// processProposalWithVoteExts checks the injected commit of a proposed block.
//
// tx[0] is written by the proposer, so everything PreBlocker reads from it
// must be checked here against what CometBFT itself vouches for: the proposed
// last commit. Only properties an honest proposer always meets are required
// (see prepareProposalWithVoteExts), so a faulty validator cannot make honest
// proposals fail. The extension signatures are checked in PreBlocker, vote by
// vote, where a bad one is skipped.
//
// The transactions after tx[0] are NOT verified here, on purpose. A block is
// rejected as a whole, so verifying them is only safe if PrepareProposal can
// never select a transaction that fails the same check on another node, and
// today it can: when an account's transaction passes the ante handler but
// does not fit the block, the EVM mempool still offers that account's next
// nonce, which then fails here with a nonce gap. Rejecting such a block on
// every validator would stall the chain. A transaction that cannot run fails
// in FinalizeBlock instead, as it always has.
func (app *EVMD) processProposalWithVoteExts() sdk.ProcessProposalHandler {
	accept := &abci.ResponseProcessProposal{Status: abci.ResponseProcessProposal_ACCEPT}
	reject := &abci.ResponseProcessProposal{Status: abci.ResponseProcessProposal_REJECT}
	return func(ctx sdk.Context, req *abci.RequestProcessProposal) (*abci.ResponseProcessProposal, error) {
		if len(req.ProposedLastCommit.Votes) == 0 {
			return accept, nil
		}
		if len(req.Txs) == 0 {
			ctx.Logger().Error("rejecting proposal: the injected commit is missing", "height", req.Height)
			return reject, nil
		}
		if err := validateInjectedCommit(req.Txs[0], req.ProposedLastCommit); err != nil {
			ctx.Logger().Error("rejecting proposal: bad injected commit", "height", req.Height, "err", err)
			return reject, nil
		}
		return accept, nil
	}
}

// validateInjectedCommit checks that bz is the extended form of the proposed
// last commit: same round, the same validators with the same power in the same
// order (so no validator appears twice and none is invented), every validator
// address 20 bytes, and every extension and signature within the size an
// honest proposer injects.
func validateInjectedCommit(bz []byte, last abci.CommitInfo) error {
	if len(bz) > maxInjectedCommitBytes(len(last.Votes)) {
		return fmt.Errorf("injected commit is %d bytes, over the limit of %d for %d votes", len(bz), maxInjectedCommitBytes(len(last.Votes)), len(last.Votes))
	}
	var ec abci.ExtendedCommitInfo
	if err := ec.Unmarshal(bz); err != nil {
		return fmt.Errorf("injected commit does not decode: %w", err)
	}
	if ec.Round != last.Round {
		return fmt.Errorf("injected commit round %d does not match last commit round %d", ec.Round, last.Round)
	}
	if len(ec.Votes) != len(last.Votes) {
		return fmt.Errorf("injected commit has %d votes, last commit has %d", len(ec.Votes), len(last.Votes))
	}
	for i, vote := range ec.Votes {
		if len(vote.Validator.Address) != crypto.AddressSize {
			return fmt.Errorf("injected commit vote %d has a %d byte validator address", i, len(vote.Validator.Address))
		}
		if !bytes.Equal(vote.Validator.Address, last.Votes[i].Validator.Address) {
			return fmt.Errorf("injected commit vote %d is from %X, last commit vote is from %X", i, vote.Validator.Address, last.Votes[i].Validator.Address)
		}
		if vote.Validator.Power != last.Votes[i].Validator.Power {
			return fmt.Errorf("injected commit vote %d has power %d, last commit vote has %d", i, vote.Validator.Power, last.Votes[i].Validator.Power)
		}
		if len(vote.VoteExtension) > maxVoteExtensionBytes {
			return fmt.Errorf("injected commit vote %d has a %d byte extension", i, len(vote.VoteExtension))
		}
		if len(vote.ExtensionSignature) > maxExtensionSignatureBytes {
			return fmt.Errorf("injected commit vote %d has a %d byte extension signature", i, len(vote.ExtensionSignature))
		}
	}
	return nil
}

// canonicalVoteExtSignBytes reproduces exactly what CometBFT signed for a vote
// extension: MarshalDelimited(CanonicalVoteExtension{extension, height, round,
// chain_id}). The client reproduces the same bytes to verify the signature.
func canonicalVoteExtSignBytes(extension []byte, height int64, round int64, chainID string) ([]byte, error) {
	cve := cmtproto.CanonicalVoteExtension{
		Extension: extension,
		Height:    height,
		Round:     round,
		ChainId:   chainID,
	}
	return protoio.MarshalDelimited(&cve)
}

// processXidVoteExtensions consumes tx[0] (the injected ExtendedCommitInfo) when
// vote extensions are active: verifies each validator's CometBFT ExtensionSignature
// against its CONSENSUS pubkey (mirrors baseapp.ValidateVoteExtensions), uses REAL
// staking power, picks the canonical (>=majority-power) block_time per digest, and
// persists the signed attestations. Runs in PreBlocker before ModuleManager.PreBlock.
//
// tx[0] is proposer-controlled input, and FinalizeBlock has no panic recovery,
// so nothing here may panic or depend on anything but the block and committed
// state. The work runs on a cached context that is written only when it
// finishes: if it panics anyway, every node drops this block's attestations
// the same way and the chain keeps going.
func (app *EVMD) processXidVoteExtensions(ctx sdk.Context, txs [][]byte) {
	cacheCtx, write := ctx.CacheContext()
	defer func() {
		if r := recover(); r != nil {
			ctx.Logger().Error("xid vote extensions: dropped this block's attestations after a panic", "height", ctx.BlockHeight(), "panic", fmt.Sprint(r))
		}
	}()
	app.recordXidVoteExtensions(cacheCtx, txs)
	write()
}

func (app *EVMD) recordXidVoteExtensions(ctx sdk.Context, txs [][]byte) {
	if len(txs) == 0 {
		return
	}
	cp := app.GetConsensusParams(ctx)
	if cp.Abci == nil || cp.Abci.VoteExtensionsEnableHeight == 0 ||
		ctx.BlockHeight() <= cp.Abci.VoteExtensionsEnableHeight {
		return // extensions not active yet -> tx[0] is a normal tx
	}
	var ec abci.ExtendedCommitInfo
	if err := ec.Unmarshal(txs[0]); err != nil {
		return
	}

	// Vote extensions are processed one block AFTER they are signed (ExtendVote at
	// H-1 -> injected into H's proposal -> consumed here in H's PreBlocker). At a
	// digest transition the previous block's votes therefore carry the OLD digest:
	// if a name changed in H-1, UpdateDomainInTree already cleared that digest's
	// attestations, and recording these stale votes would repopulate it, leaking a
	// residual attestation set (+ block_time) that never gets cleaned. Only ever
	// record attestations for the digest that is current NOW; the client only
	// verifies against the current finalized digest, so stale-digest votes are
	// useless. (Costs a just-changed digest one extra block to finalize.)
	curDigest, hasCur := app.XIDKeeper.GetStateDigest(ctx)
	if !hasCur || curDigest.Digest == "" {
		return
	}

	chainID := ctx.ChainID()
	signedHeight := ctx.BlockHeight() - 1 // the extensions were signed at the previous height
	round := int64(ec.Round)

	// Every verified extension is for curDigest, so the tally is by block time.
	powerByTime := map[int64]uint64{}
	type verifiedExt struct {
		valcons string
		pubkey  string
		bt      int64
		ext     []byte
		sig     []byte
		power   uint64
	}
	var verified []verifiedExt
	seen := map[string]struct{}{}

	for _, vote := range ec.Votes {
		if vote.BlockIdFlag != cmtproto.BlockIDFlagCommit ||
			len(vote.VoteExtension) == 0 || len(vote.ExtensionSignature) == 0 {
			continue
		}
		// A consensus address is 20 bytes. The staking lookup below panics on
		// one longer than 255.
		if len(vote.Validator.Address) != crypto.AddressSize {
			continue
		}
		if len(vote.VoteExtension) > maxVoteExtensionBytes ||
			len(vote.ExtensionSignature) > maxExtensionSignatureBytes {
			continue
		}
		// One vote per validator: a repeated entry must not add power twice.
		if _, dup := seen[string(vote.Validator.Address)]; dup {
			continue
		}
		var ext xidtypes.AttestationVoteExtension
		if err := ext.Unmarshal(vote.VoteExtension); err != nil {
			continue
		}
		// Skip votes signed over a since-superseded digest (see curDigest above).
		if ext.Digest != curDigest.Digest {
			continue
		}
		valcons := sdk.ConsAddress(vote.Validator.Address)
		validator, err := app.StakingKeeper.GetValidatorByConsAddr(ctx, valcons)
		if err != nil || validator.GetStatus() != stakingtypes.Bonded {
			continue
		}
		consPub, err := validator.ConsPubKey()
		if err != nil {
			continue
		}
		signBytes, err := canonicalVoteExtSignBytes(vote.VoteExtension, signedHeight, round, chainID)
		if err != nil || !consPub.VerifySignature(signBytes, vote.ExtensionSignature) {
			continue
		}
		power := uint64(validator.GetConsensusPower(sdk.DefaultPowerReduction))
		if power == 0 {
			continue
		}
		seen[string(vote.Validator.Address)] = struct{}{}
		verified = append(verified, verifiedExt{
			valcons: valcons.String(),
			pubkey:  hex.EncodeToString(consPub.Bytes()),
			bt:      ext.BlockTime,
			ext:     vote.VoteExtension,
			sig:     vote.ExtensionSignature,
			power:   power,
		})
		powerByTime[ext.BlockTime] += power
	}
	if len(verified) == 0 {
		return
	}

	// Canonical block_time = the one with the most verified power (honest
	// validators, >=2/3, all sign the same time under PBTS). The times are
	// walked in ascending order so that equal power always resolves the same
	// way on every node: the earliest time wins.
	times := make([]int64, 0, len(powerByTime))
	for bt := range powerByTime {
		times = append(times, bt)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	majTime := times[0]
	for _, bt := range times[1:] {
		if powerByTime[bt] > powerByTime[majTime] {
			majTime = bt
		}
	}

	for _, v := range verified {
		if v.bt != majTime {
			continue
		}
		app.XIDKeeper.RecordSignedAttestation(ctx, xidtypes.Attestation{
			ValidatorAddr:     v.valcons,
			ValidatorConsAddr: v.valcons,
			Digest:            curDigest.Digest,
			Signature:         hex.EncodeToString(v.sig),
			Ed25519Pubkey:     v.pubkey,
			Height:            uint64(signedHeight),
			Round:             uint64(round),
			VoteExtension:     v.ext,
			VotingPower:       v.power,
		})
	}
	app.XIDKeeper.SetDigestBlockTime(ctx, curDigest.Digest, majTime)
}
