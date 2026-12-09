package keeper_test

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/cosmos/evm/x/epixmint"
	"github.com/cosmos/evm/x/epixmint/keeper"
	"github.com/cosmos/evm/x/epixmint/types"

	corestore "cosmossdk.io/core/store"
	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

type KeeperTestSuite struct {
	suite.Suite

	ctx                sdk.Context
	keeper             keeper.Keeper
	bankKeeper         *MockBankKeeper
	accountKeeper      *MockAccountKeeper
	distributionKeeper *MockDistributionKeeper
	stakingKeeper      *MockStakingKeeper
	cdc                codec.BinaryCodec
}

func TestKeeperTestSuite(t *testing.T) {
	suite.Run(t, new(KeeperTestSuite))
}

func (s *KeeperTestSuite) SetupTest() {
	encCfg := moduletestutil.MakeTestEncodingConfig(epixmint.AppModuleBasic{})
	key := storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(s.T(), key, storetypes.NewTransientStoreKey("transient_test"))
	s.ctx = testCtx.Ctx

	s.cdc = encCfg.Codec
	s.bankKeeper = &MockBankKeeper{}
	s.accountKeeper = &MockAccountKeeper{}
	s.distributionKeeper = &MockDistributionKeeper{}
	// Default to a single bonded validator so the normal staking-reward path is exercised
	s.stakingKeeper = &MockStakingKeeper{validators: []stakingtypes.Validator{bondedValidator("val1", 100)}}

	s.keeper = keeper.NewKeeper(
		s.cdc,
		key,
		s.bankKeeper,
		s.accountKeeper,
		s.distributionKeeper,
		s.stakingKeeper,
		authtypes.NewModuleAddress("gov").String(),
	)
}

// bondedValidator builds a bonded validator with the given operator name and token amount.
func bondedValidator(name string, tokens int64) stakingtypes.Validator {
	return stakingtypes.Validator{
		OperatorAddress: sdk.ValAddress([]byte(name)).String(),
		Status:          stakingtypes.Bonded,
		Tokens:          math.NewInt(tokens),
	}
}

func (s *KeeperTestSuite) TestGetSetParams() {
	params := types.DefaultParams()

	// Test setting params
	err := s.keeper.SetParams(s.ctx, params)
	s.Require().NoError(err)

	// Test getting params
	retrievedParams := s.keeper.GetParams(s.ctx)
	s.Require().Equal(params, retrievedParams)
}

func (s *KeeperTestSuite) TestMintCoins() {
	// Set up default params
	params := types.DefaultParams()
	err := s.keeper.SetParams(s.ctx, params)
	s.Require().NoError(err)

	// Mock current supply (below max)
	currentSupply, _ := math.NewIntFromString("1000000000000000000000000000") // 1B EPIX in aepix
	s.bankKeeper.SetSupply(params.MintDenom, currentSupply)

	// Test minting
	err = s.keeper.MintCoins(s.ctx)
	s.Require().NoError(err)

	// Verify mint was called
	s.Require().True(s.bankKeeper.MintCalled)
	s.Require().True(s.bankKeeper.SendCalled)
}

func (s *KeeperTestSuite) TestMintCoins_MaxSupplyReached() {
	// Set up default params
	params := types.DefaultParams()
	err := s.keeper.SetParams(s.ctx, params)
	s.Require().NoError(err)

	// Mock current supply at max
	s.bankKeeper.SetSupply(params.MintDenom, params.MaxSupply)

	// Test minting when max supply is reached
	err = s.keeper.MintCoins(s.ctx)
	s.Require().NoError(err)

	// Verify no mint was called
	s.Require().False(s.bankKeeper.MintCalled)
	s.Require().False(s.bankKeeper.SendCalled)
}

func (s *KeeperTestSuite) TestMintCoins_NearMaxSupply() {
	// Set up default params
	params := types.DefaultParams()
	err := s.keeper.SetParams(s.ctx, params)
	s.Require().NoError(err)

	// Calculate tokens per block using dynamic emission (at genesis, it's the initial amount)
	secondsPerYear := uint64(365 * 24 * 60 * 60)
	blocksPerYear := secondsPerYear / params.BlockTimeSeconds
	tokensPerBlock := params.InitialAnnualMintAmount.Quo(math.NewIntFromUint64(blocksPerYear))

	// Mock current supply very close to max (less than one block's worth)
	nearMaxSupply := params.MaxSupply.Sub(tokensPerBlock.QuoRaw(2)) // Half a block's worth below max
	s.bankKeeper.SetSupply(params.MintDenom, nearMaxSupply)

	// Test minting
	err = s.keeper.MintCoins(s.ctx)
	s.Require().NoError(err)

	// Verify mint was called with reduced amount
	s.Require().True(s.bankKeeper.MintCalled)
	s.Require().True(s.bankKeeper.SendCalled)

	// Verify the minted amount was capped
	expectedMintAmount := params.MaxSupply.Sub(nearMaxSupply)
	s.Require().Equal(expectedMintAmount, s.bankKeeper.LastMintedAmount)
}

func (s *KeeperTestSuite) TestMintCoins_NoBondedValidators() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	currentSupply, _ := math.NewIntFromString("1000000000000000000000000000") // 1B EPIX in aepix
	s.bankKeeper.SetSupply(params.MintDenom, currentSupply)

	// No bonded validators at all
	s.stakingKeeper.validators = nil

	s.Require().NoError(s.keeper.MintCoins(s.ctx))
	s.Require().True(s.bankKeeper.MintCalled)

	// Nothing must be moved to the distribution module: the epixmint module
	// account has to keep the coins so it can fund the community pool itself.
	s.Require().False(s.bankKeeper.SendCalled)
	s.Require().Empty(s.distributionKeeper.AllocateCalls)

	// Both the community share and the redirected staking share are funded
	// from the epixmint module account and add up to the full minted amount.
	epixmintAddr := authtypes.NewModuleAddress(types.ModuleName)
	s.Require().Len(s.distributionKeeper.FundCalls, 2)
	funded := math.ZeroInt()
	for _, call := range s.distributionKeeper.FundCalls {
		s.Require().Equal(epixmintAddr, call.Sender)
		funded = funded.Add(call.Amount.AmountOf(params.MintDenom))
	}
	s.Require().Equal(s.bankKeeper.LastMintedAmount, funded)
}

func (s *KeeperTestSuite) TestMintCoins_BondedValidatorsWithZeroPower() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	currentSupply, _ := math.NewIntFromString("1000000000000000000000000000")
	s.bankKeeper.SetSupply(params.MintDenom, currentSupply)

	// Bonded but with zero tokens: total voting power is zero, so the staking
	// share must also be redirected to the community pool.
	s.stakingKeeper.validators = []stakingtypes.Validator{bondedValidator("val1", 0)}

	s.Require().NoError(s.keeper.MintCoins(s.ctx))
	s.Require().False(s.bankKeeper.SendCalled)
	s.Require().Empty(s.distributionKeeper.AllocateCalls)
	s.Require().Len(s.distributionKeeper.FundCalls, 2)
}

func (s *KeeperTestSuite) TestMintCoins_ProportionalAllocation() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	currentSupply, _ := math.NewIntFromString("1000000000000000000000000000")
	s.bankKeeper.SetSupply(params.MintDenom, currentSupply)

	s.stakingKeeper.validators = []stakingtypes.Validator{
		bondedValidator("val1", 300),
		bondedValidator("val2", 100),
		{OperatorAddress: sdk.ValAddress([]byte("unbonded")).String(), Status: stakingtypes.Unbonded, Tokens: math.NewInt(1000)},
	}

	s.Require().NoError(s.keeper.MintCoins(s.ctx))
	s.Require().True(s.bankKeeper.MintCalled)
	s.Require().True(s.bankKeeper.SendCalled)

	// The community share is funded first.
	s.Require().NotEmpty(s.distributionKeeper.FundCalls)
	expectedCommunity := params.CommunityPoolRate.MulInt(s.bankKeeper.LastMintedAmount).TruncateInt()
	s.Require().Equal(expectedCommunity, s.distributionKeeper.FundCalls[0].Amount.AmountOf(params.MintDenom))

	// Only bonded validators receive allocations, proportional to voting
	// power and rounded down to whole coins.
	stakingShare := s.bankKeeper.LastMintedAmount.Sub(expectedCommunity)
	s.Require().Len(s.distributionKeeper.AllocateCalls, 2)
	val1 := stakingShare.MulRaw(3).QuoRaw(4)
	val2 := stakingShare.QuoRaw(4)
	s.Require().Equal(math.LegacyNewDecFromInt(val1), s.distributionKeeper.AllocateCalls[0].Tokens.AmountOf(params.MintDenom))
	s.Require().Equal(math.LegacyNewDecFromInt(val2), s.distributionKeeper.AllocateCalls[1].Tokens.AmountOf(params.MintDenom))

	// Exactly what the validators were credited with was sent to the
	// distribution module.
	s.Require().Equal(val1.Add(val2), s.bankKeeper.LastSentAmount)
}

// The coins sent to the distribution module must be exactly the sum of what
// the validators are credited with, and every minted coin must end up either
// with a validator or in the community pool. The stake sets are ones where
// rounded decimal shares do not add up to 1.
func (s *KeeperTestSuite) TestMintCoins_AllocationMatchesCoinsSent() {
	million := math.NewIntWithDecimal(1, 24) // 1M EPIX in aepix

	equal := func(n int, stake int64) []math.Int {
		out := make([]math.Int, n)
		for i := range out {
			out[i] = million.MulRaw(stake)
		}
		return out
	}

	uneven := make([]math.Int, 21)
	for i := range uneven {
		// 21 stakes with no common pattern
		uneven[i] = million.MulRaw(int64(i*i + 3)).AddRaw(int64(7919 * (i + 1)))
	}

	testCases := []struct {
		name   string
		stakes []math.Int
	}{
		{"5:5:5:3 used to credit more than was sent", []math.Int{million.MulRaw(5), million.MulRaw(5), million.MulRaw(5), million.MulRaw(3)}},
		{"nine equal used to credit less than was sent", equal(9, 1)},
		{"three equal", equal(3, 1)},
		{"twenty at 7 and one at 4", append(equal(20, 7), million.MulRaw(4))},
		{"two validators", []math.Int{million.MulRaw(7), million.MulRaw(3)}},
		{"21 uneven stakes", uneven},
		{"one validator far smaller than the rest", []math.Int{million.MulRaw(1000), million.MulRaw(999), math.OneInt()}},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.SetupTest()
			params := types.DefaultParams()
			s.Require().NoError(s.keeper.SetParams(s.ctx, params))
			s.bankKeeper.SetSupply(params.MintDenom, math.NewIntWithDecimal(1, 27))

			s.stakingKeeper.validators = nil
			total := math.ZeroInt()
			for i, stake := range tc.stakes {
				s.stakingKeeper.validators = append(s.stakingKeeper.validators, stakingtypes.Validator{
					OperatorAddress: sdk.ValAddress(fmt.Appendf(nil, "val%02d", i)).String(),
					Status:          stakingtypes.Bonded,
					Tokens:          stake,
				})
				total = total.Add(stake)
			}

			s.Require().NoError(s.keeper.MintCoins(s.ctx))
			s.Require().True(s.bankKeeper.SendCalled)

			minted := s.bankKeeper.LastMintedAmount
			sent := s.bankKeeper.LastSentAmount
			communityShare := params.CommunityPoolRate.MulInt(minted).TruncateInt()
			stakingShare := minted.Sub(communityShare)

			// Credited to validators == coins sent to the distribution module.
			allocated := math.LegacyZeroDec()
			for _, call := range s.distributionKeeper.AllocateCalls {
				amount := call.Tokens.AmountOf(params.MintDenom)
				s.Require().True(amount.IsInteger(), "validator amount %s is not a whole coin", amount)
				allocated = allocated.Add(amount)

				// Each validator gets its exact share rounded down.
				tokens := call.Validator.GetTokens()
				s.Require().Equal(stakingShare.Mul(tokens).Quo(total), amount.TruncateInt())
			}
			s.Require().Equal(math.LegacyNewDecFromInt(sent).String(), allocated.String())

			// Nothing is lost: sent + community pool funding == minted.
			funded := math.ZeroInt()
			for _, call := range s.distributionKeeper.FundCalls {
				funded = funded.Add(call.Amount.AmountOf(params.MintDenom))
			}
			s.Require().Equal(minted, sent.Add(funded))

			// The rounding remainder is less than one base unit per validator.
			remainder := stakingShare.Sub(sent)
			s.Require().False(remainder.IsNegative())
			s.Require().True(remainder.LT(math.NewInt(int64(len(tc.stakes)))), "remainder %s", remainder)
		})
	}
}

// Only the bonded set is loaded: the number of validator records read per
// block must not grow with the number of unbonded validator records.
func (s *KeeperTestSuite) TestMintCoins_LoadsOnlyBondedValidators() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	currentSupply, _ := math.NewIntFromString("1000000000000000000000000000")
	s.bankKeeper.SetSupply(params.MintDenom, currentSupply)

	// Operator names are chosen so that address order is not insertion order.
	s.stakingKeeper.validators = []stakingtypes.Validator{
		bondedValidator("val-c", 100),
		bondedValidator("val-a", 300),
		bondedValidator("val-b", 200),
	}
	for i := 0; i < 500; i++ {
		s.stakingKeeper.validators = append(s.stakingKeeper.validators, stakingtypes.Validator{
			OperatorAddress: sdk.ValAddress(fmt.Appendf(nil, "dust-%04d", i)).String(),
			Status:          stakingtypes.Unbonded,
			Tokens:          math.OneInt(),
		})
	}

	s.Require().NoError(s.keeper.MintCoins(s.ctx))

	s.Require().Zero(s.stakingKeeper.GetAllValidatorsCalls, "minting must not scan every validator record")
	s.Require().Len(s.stakingKeeper.GetValidatorCalls, 3, "only the bonded validators may be loaded")
	s.Require().Zero(s.stakingKeeper.OpenIterators, "the index iterator must be closed")

	// Validators are paid in operator address order, as before.
	s.Require().Len(s.distributionKeeper.AllocateCalls, 3)
	var paid []string
	for _, call := range s.distributionKeeper.AllocateCalls {
		paid = append(paid, call.Validator.GetOperator())
	}
	s.Require().Equal([]string{
		sdk.ValAddress([]byte("val-a")).String(),
		sdk.ValAddress([]byte("val-b")).String(),
		sdk.ValAddress([]byte("val-c")).String(),
	}, paid)
}

// An index entry that does not point at a bonded validator is skipped. The
// staking module does not leave such entries behind at the start of a block,
// but the minting must not depend on that.
func (s *KeeperTestSuite) TestMintCoins_SkipsIndexEntriesThatAreNotBonded() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	currentSupply, _ := math.NewIntFromString("1000000000000000000000000000")
	s.bankKeeper.SetSupply(params.MintDenom, currentSupply)

	unbonding := stakingtypes.Validator{
		OperatorAddress: sdk.ValAddress([]byte("leaving")).String(),
		Status:          stakingtypes.Unbonding,
		Tokens:          math.NewInt(1000),
	}
	s.stakingKeeper.validators = []stakingtypes.Validator{bondedValidator("val1", 100), unbonding}
	s.stakingKeeper.extraIndexEntries = []sdk.ValAddress{
		sdk.ValAddress([]byte("leaving")),
		sdk.ValAddress([]byte("no-record")),
	}

	s.Require().NoError(s.keeper.MintCoins(s.ctx))
	s.Require().Zero(s.stakingKeeper.OpenIterators)
	s.Require().Len(s.distributionKeeper.AllocateCalls, 1)
	s.Require().Equal(sdk.ValAddress([]byte("val1")).String(), s.distributionKeeper.AllocateCalls[0].Validator.GetOperator())
}

// Mock implementations
type MockBankKeeper struct {
	supply           map[string]math.Int
	MintCalled       bool
	SendCalled       bool
	LastMintedAmount math.Int
	LastMintedDenom  string
	LastSentAmount   math.Int
}

func (m *MockBankKeeper) GetSupply(ctx context.Context, denom string) sdk.Coin {
	if amount, exists := m.supply[denom]; exists {
		return sdk.NewCoin(denom, amount)
	}
	return sdk.NewCoin(denom, math.ZeroInt())
}

func (m *MockBankKeeper) SetSupply(denom string, amount math.Int) {
	if m.supply == nil {
		m.supply = make(map[string]math.Int)
	}
	m.supply[denom] = amount
}

func (m *MockBankKeeper) MintCoins(ctx context.Context, moduleName string, amt sdk.Coins) error {
	m.MintCalled = true
	if len(amt) > 0 {
		m.LastMintedAmount = amt[0].Amount
		m.LastMintedDenom = amt[0].Denom
	}
	return nil
}

func (m *MockBankKeeper) SendCoinsFromModuleToModule(ctx context.Context, senderModule, recipientModule string, amt sdk.Coins) error {
	m.SendCalled = true
	if len(amt) > 0 {
		m.LastSentAmount = amt[0].Amount
	}
	return nil
}

type MockAccountKeeper struct{}

func (m *MockAccountKeeper) GetModuleAddress(name string) sdk.AccAddress {
	return authtypes.NewModuleAddress(name)
}

func (m *MockAccountKeeper) GetModuleAccount(ctx context.Context, name string) sdk.ModuleAccountI {
	return nil
}

// FundCall records a FundCommunityPool invocation.
type FundCall struct {
	Amount sdk.Coins
	Sender sdk.AccAddress
}

// AllocateCall records an AllocateTokensToValidator invocation.
type AllocateCall struct {
	Validator stakingtypes.ValidatorI
	Tokens    sdk.DecCoins
}

// MockDistributionKeeper implements the DistributionKeeper interface for testing
type MockDistributionKeeper struct {
	FundCalls     []FundCall
	AllocateCalls []AllocateCall
}

func (m *MockDistributionKeeper) FundCommunityPool(ctx context.Context, amount sdk.Coins, sender sdk.AccAddress) error {
	m.FundCalls = append(m.FundCalls, FundCall{Amount: amount, Sender: sender})
	return nil
}

func (m *MockDistributionKeeper) AllocateTokensToValidator(ctx context.Context, val stakingtypes.ValidatorI, tokens sdk.DecCoins) error {
	m.AllocateCalls = append(m.AllocateCalls, AllocateCall{Validator: val, Tokens: tokens})
	return nil
}

// MockStakingKeeper implements the StakingKeeper interface for testing.
//
// validators holds every validator record. Like the staking module, the mock
// keeps a last-validator-power index with one entry per bonded validator.
// extraIndexEntries adds index entries on top of that, to test entries that
// do not point at a bonded validator.
type MockStakingKeeper struct {
	validators        []stakingtypes.Validator
	extraIndexEntries []sdk.ValAddress

	// GetValidatorCalls lists the operators whose records were loaded.
	GetValidatorCalls []sdk.ValAddress
	// GetAllValidatorsCalls counts full scans over every validator record.
	GetAllValidatorsCalls int
	// OpenIterators counts iterators that were handed out and not closed.
	OpenIterators int
}

func (m *MockStakingKeeper) LastValidatorsIterator(ctx context.Context) (corestore.Iterator, error) {
	var keys [][]byte
	for _, validator := range m.validators {
		if !validator.IsBonded() {
			continue
		}
		operator, err := sdk.ValAddressFromBech32(validator.OperatorAddress)
		if err != nil {
			return nil, err
		}
		keys = append(keys, stakingtypes.GetLastValidatorPowerKey(operator))
	}
	for _, operator := range m.extraIndexEntries {
		keys = append(keys, stakingtypes.GetLastValidatorPowerKey(operator))
	}
	// A store iterates in key order.
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i], keys[j]) < 0 })

	m.OpenIterators++
	return &mockIterator{keys: keys, onClose: func() { m.OpenIterators-- }}, nil
}

func (m *MockStakingKeeper) GetValidator(ctx context.Context, addr sdk.ValAddress) (stakingtypes.Validator, error) {
	m.GetValidatorCalls = append(m.GetValidatorCalls, addr)
	for _, validator := range m.validators {
		if validator.OperatorAddress == addr.String() {
			return validator, nil
		}
	}
	return stakingtypes.Validator{}, stakingtypes.ErrNoValidatorFound
}

// GetAllValidators is not part of the StakingKeeper interface. The mock keeps
// it so tests can assert that nothing scans every validator record.
func (m *MockStakingKeeper) GetAllValidators(ctx context.Context) ([]stakingtypes.Validator, error) {
	m.GetAllValidatorsCalls++
	return m.validators, nil
}

func (m *MockStakingKeeper) BondedRatio(ctx context.Context) (ratio math.LegacyDec, err error) {
	return math.LegacyNewDec(1), nil
}

// mockIterator walks a fixed list of keys.
type mockIterator struct {
	keys    [][]byte
	pos     int
	onClose func()
}

func (it *mockIterator) Domain() (start, end []byte) { return nil, nil }
func (it *mockIterator) Valid() bool                 { return it.pos < len(it.keys) }
func (it *mockIterator) Next()                       { it.pos++ }
func (it *mockIterator) Key() []byte                 { return it.keys[it.pos] }
func (it *mockIterator) Value() []byte               { return nil }
func (it *mockIterator) Error() error                { return nil }
func (it *mockIterator) Close() error {
	it.onClose()
	return nil
}
