# EpixMint Module

The EpixMint module implements a dynamic token emission system with exponential decay for the EpixChain blockchain.

## Overview

The EpixMint module replaces the standard Cosmos SDK mint module with a custom implementation that provides:

- **Dynamic emission rates** that fall a little every block
- **A fixed mint per block**, worked out from the `block_time_seconds` parameter
- **Maximum supply protection** to prevent exceeding the 42B EPIX cap
- **Governance-controlled parameters** for flexibility
- **A network-wide minimum self-delegation** for new validators

## Tokenomics

### Emission Schedule

- **Initial Annual Emission**: 10.527 billion EPIX per year (the rate at genesis, not the amount minted in year 1)
- **Annual Reduction Rate**: 25% per year (applied a little every block)
- **Decay Period**: 20 years
- **Tail Emission**: From year 20 on, emission continues at ~33.4M EPIX/year
- **Maximum Supply**: 42 billion EPIX (nothing is minted while the supply is at or above it)

#### Emission Curve Visualization

```mermaid
%%{init: {'theme':'dark'}}%%
xychart-beta
    title "EpixChain Emission Rate at the Start of Each Year - Years 1-20"
    x-axis [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20]
    y-axis "Emission Rate (Billion EPIX per year)" 0 --> 12
    line [10.527, 7.895, 5.921, 4.441, 3.331, 2.498, 1.874, 1.405, 1.054, 0.790, 0.593, 0.445, 0.334, 0.250, 0.188, 0.141, 0.106, 0.079, 0.059, 0.045]
```

The rate falls during the year, so the amount minted in a year is 87.5% of the rate the year starts with: about 9.21B EPIX in year 1, 6.91B in year 2 and so on.

#### Cumulative Minted Amount

```mermaid
%%{init: {'theme':'dark'}}%%
xychart-beta
    title "EpixChain Cumulative Minted Amount - Years 1-20"
    x-axis [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20]
    y-axis "Cumulative Minted (Billion EPIX)" 0 --> 40
    line [9.2, 16.1, 21.3, 25.2, 28.1, 30.3, 31.9, 33.2, 34.1, 34.8, 35.3, 35.7, 36.0, 36.2, 36.4, 36.5, 36.6, 36.6, 36.7, 36.7]
```

> **Note**: With per-block decay, approximately 36.7B EPIX is minted in the first 20 years. From year 20 on, a constant "tail emission" of ~33.4M EPIX/year continues until the 42B max supply is reached, about 177 years after genesis. Years here are schedule years, see "Emission Formula".

### Emission Formula

The module mints a fixed amount in every block:

```
blocks_per_year  = 31,536,000 / block_time_seconds
years_elapsed    = anchor_years + (height - anchor_height) / blocks_per_year
current_rate     = initial_amount × (1 - reduction_rate)^years_elapsed
tokens_per_block = current_rate / blocks_per_year
```

Where:
- `initial_amount` = 10.527B EPIX
- `reduction_rate` = 0.25 (25%)
- `blocks_per_year` = 5,256,000 with the default 6 second block time
- `anchor_height` and `anchor_years` are the emission anchor. A chain that has no anchor stored uses height 0 and 0 years, so `years_elapsed` is `height / blocks_per_year`

For a whole number of years the power is exact. Inside a year the rate is interpolated in a straight line between the two year boundaries. From `years_elapsed` = 20 on, the factor stays at `(1 - reduction_rate)^20`.

The schedule is counted in blocks, not in real time. The module does not read block timestamps. One schedule year is `blocks_per_year` blocks, which is one real year only if blocks are really made every `block_time_seconds` seconds.

### Emission Anchor

The emission anchor is a height and the schedule years elapsed at that height. It exists so that the position on the schedule is kept when the meaning of a block changes:

- **`block_time_seconds` changes.** Before the new value is stored, the module stores an anchor for the current height with the years elapsed under the old value. Blocks after it are counted with the new blocks per year. The annual rate is the same right before and right after the change, and only the amount per block changes.
- **A chain is started from an exported genesis.** `ExportGenesis` writes the schedule position of the next block as `emission_years_elapsed`. `InitGenesis` anchors that position at the first block of the new chain, whatever its initial height is. A zero height export therefore goes on from the same point of the decay curve.

A genesis without `emission_years_elapsed` stores no anchor, and the position of a block is its height divided by the blocks per year. Set `emission_years_elapsed` to `"0"` to start the schedule at the first block of a chain whose initial height is not 1.

### Emission Distribution

- **98%** to staking rewards (validators and delegators)
- **2%** to community pool

## Parameters

| Parameter | Type | Description | Default |
|-----------|------|-------------|---------|
| `mint_denom` | string | Denomination to mint. Set at genesis, governance cannot change it | "aepix" |
| `initial_annual_mint_amount` | Int | Annual emission rate at the start of the schedule. Must be positive and not above `max_supply` | 10.527B EPIX |
| `annual_reduction_rate` | Dec | Reduction of the emission rate per year, from 0 up to but not including 1 | 0.25 (25%) |
| `block_time_seconds` | uint64 | Expected block time, used to work out the blocks per year. From 1 to 31,536,000 | 6 seconds |
| `max_supply` | Int | Ceiling on the total supply of `mint_denom`. Must be positive | 42B EPIX |
| `community_pool_rate` | Dec | Community pool allocation | 0.02 (2%) |
| `staking_rewards_rate` | Dec | Staking rewards allocation | 0.98 (98%) |
| `min_validator_self_delegation` | Int | Minimum self-delegation to create a validator. Must be positive | 1,000,000 EPIX |

`community_pool_rate` and `staking_rewards_rate` must add up to exactly 1.

`MsgUpdateParams` replaces the whole parameter set. A parameter left out of a proposal arrives as zero, which is rejected for the amounts above but is a valid value for `annual_reduction_rate` and `community_pool_rate`. Always include all eight.

## Key Features

### 1. Emission per Block

The amount minted per block comes from the `block_time_seconds` parameter, not from measured block times. If governance changes the parameter, the per-block amount changes so that the annual rate stays the same, and the emission anchor keeps the chain at the same point of the schedule.

If blocks are really made faster or slower than `block_time_seconds` says, the chain mints more or less per real year by the same ratio, and the yearly reductions arrive earlier or later. The real block time is set by the validators' consensus settings (`timeout_commit`), so governance has to keep `block_time_seconds` in line with it.

### 2. Per-Block Decay

Instead of step-wise annual reductions, the rate is reduced a little in every block. Year boundaries are exact powers of the retention rate, and the rate moves in a straight line between them.

### 3. Maximum Supply Protection

The total supply of `mint_denom` never goes above `max_supply` through minting:
- Nothing is minted while the supply is at or above `max_supply`
- The last mint is cut down to the room that is left
- A zero amount is never minted

`max_supply` is a ceiling on the supply that exists, not a budget of coins that can ever be minted. Coins that are burned lower the supply and make room under the ceiling. Burned xID registration fees, for example, are minted again over time through the emission, and go to stakers and the community pool. Once the supply has reached `max_supply`, minting starts again whenever a burn takes the supply below it.

### 4. Distribution

Each block, `community_pool_rate` of the minted amount goes to the community pool and the rest is split between the bonded validators in proportion to their tokens. Each validator's share is rounded down to a whole base unit, and the few base units left over go to the community pool, so the distribution module is credited with exactly the coins it receives. With no bonded validators, everything goes to the community pool.

### 5. Minimum Validator Self-Delegation

A new validator must have a `min_self_delegation`, and therefore a self-delegation, of at least `min_validator_self_delegation`. The check runs in a staking hook, so it applies to a plain `MsgCreateValidator`, to one wrapped in an authz `MsgExec` and to one made through the EVM staking precompile. Validators that already exist and genesis validators are not checked.

### 6. Governance Integration

All parameters except `mint_denom` can be updated via governance proposals using the `MsgUpdateParams` message.

## Queries

### Current Emission Rate
```bash
epixd query epixmint annual-provisions
```

Returns the annual emission rate at the current height in base units. It is never more than the room left under `max_supply`, and it is zero once the supply has reached `max_supply`.

### Current Inflation Rate
```bash
epixd query epixmint inflation
```

Returns the annual emission rate divided by the current supply, as a fraction: `0.25` means 25% per year.

### Current Supply
```bash
epixd query epixmint current-supply
```

### Maximum Supply
```bash
epixd query epixmint max-supply
```

### Parameters
```bash
epixd query epixmint params
```

### Supply by Denomination
```bash
# Query supply in aepix (base denomination with 18 decimals)
epixd query epixmint supply-of aepix

# Query supply in epix (display denomination, returns integer EPIX units)
# Note: Fractional EPIX amounts are truncated (e.g., 1.7 EPIX returns 1)
epixd query epixmint supply-of epix
```

## REST API Endpoints

The EpixMint module exposes the following REST API endpoints:

- `GET /epix/mint/v1beta1/params` - Query module parameters
- `GET /epix/mint/v1beta1/inflation` - Query current inflation rate (a fraction, 0.25 means 25%)
- `GET /epix/mint/v1beta1/annual_provisions` - Query the current annual emission rate
- `GET /epix/mint/v1beta1/current_supply` - Query current supply (mint denomination)
- `GET /epix/mint/v1beta1/max_supply` - Query maximum supply
- `GET /epix/mint/v1beta1/supply/{denom}` - Query supply of specific denomination

### Examples

```bash
# Query supply in aepix (base denomination)
curl http://localhost:1317/epix/mint/v1beta1/supply/aepix

# Query supply in epix (display denomination, returns integer EPIX units)
curl http://localhost:1317/epix/mint/v1beta1/supply/epix
```

## Simple Supply API

For trackers that require simple parameter-based queries, EpixChain provides a simplified API endpoint:

```bash
# Get total supply - returns plain text number
curl http://localhost:1317/api.dws?q=totalcoins

# Get circulating supply: total supply minus the community pool
curl http://localhost:1317/api.dws?q=circulatingsupply

# Get maximum supply
curl http://localhost:1317/api.dws?q=maxsupply
```

All responses are returned as plain text numbers in whole EPIX units (not aepix). `totalcoins` and `circulatingsupply` are not the same number: they differ by the balance of the community pool, which receives 2% of every mint.

The same values are served as JSON, with full precision, at `/supply/total`, `/supply/circulating` and `/supply/max`.

**Note**: When querying for `epix`, the response returns the supply as an integer number of EPIX tokens. Fractional amounts are truncated following Cosmos SDK conventions.

## CLI Commands

### Update Parameters (Governance)

`MsgUpdateParams` can only be executed by the governance module, so the
command submits a governance proposal that carries it. All eight parameters
must be given, because the proposal replaces the whole parameter set. Copy the
values you do not want to change from `epixd query epixmint params`.

```bash
epixd tx epixmint update-params \
  aepix \
  10527000000000000000000000000 \
  0.25 \
  6 \
  42000000000000000000000000000 \
  0.02 \
  0.98 \
  1000000000000000000000000 \
  --title "Update EpixMint parameters" \
  --summary "Why the change is needed" \
  --deposit 1000000000000000000000aepix \
  --from mykey
```

The arguments are, in order: `mint_denom`, `initial_annual_mint_amount`,
`annual_reduction_rate`, `block_time_seconds`, `max_supply`,
`community_pool_rate`, `staking_rewards_rate` and
`min_validator_self_delegation`. Add `--generate-only` to print the
transaction without sending it.

A proposal written as a JSON file is submitted with
`epixd tx gov submit-proposal proposal.json`. See
`docs/epixmint-governance-proposal-example.json` for the format.

## Migration from Standard Mint Module

The EpixMint module is designed to replace the standard Cosmos SDK mint module:

1. **Disable standard mint**: Set inflation parameters to zero
2. **Enable EpixMint**: Configure with desired parameters
3. **Governance control**: Both modules support parameter updates via governance

## Mathematical Verification

The emission schedule uses smooth per-block exponential decay:

- **Year 1**: ~9.2B EPIX minted (rate starts at 10.527B, ends at 7.895B)
- **Year 5**: ~2.9B EPIX minted
- **Year 10**: ~692M EPIX minted
- **Year 20**: ~39M EPIX minted
- **From Year 21**: ~33.4M EPIX/year (constant tail emission)
- **Total minted by the end of Year 20**: ~36.7B EPIX
- **Max Supply Reached**: about 177 years after genesis

The tail emission (constant rate from year 20 on) means the chain eventually reaches the 42B max supply. Minting never takes the supply above 42B EPIX.

These figures assume the default parameters, no burns and blocks made every `block_time_seconds` seconds.
