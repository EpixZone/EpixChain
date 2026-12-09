# EpixChain Governance Guide

This guide explains how to create and submit governance proposals to modify EpixChain parameters, specifically focusing on the EpixMint module parameters.

## Table of Contents

- [Overview](#overview)
- [EpixMint Parameters](#epixmint-parameters)
- [Creating a Governance Proposal](#creating-a-governance-proposal)
- [Submitting the Proposal](#submitting-the-proposal)
- [Funding the Proposal](#funding-the-proposal)
- [Voting Process](#voting-process)
- [Example: Changing Block Time](#example-changing-block-time)
- [Troubleshooting](#troubleshooting)

## Overview

EpixChain uses on-chain governance to allow stakeholders to propose and vote on parameter changes. The governance process ensures that important network changes are decided democratically by token holders and validators.

### Governance Process Flow

1. **Proposal Creation** - Create a JSON proposal file
2. **Proposal Submission** - Submit the proposal on-chain
3. **Deposit Period** - Fund the proposal to move it to voting
4. **Voting Period** - Validators and delegators vote
5. **Execution** - If passed, changes are automatically applied

## EpixMint Parameters

The EpixMint module controls token emission with the following parameters:

| Parameter | Type | Description | Current Default |
|-----------|------|-------------|-----------------|
| `mint_denom` | string | Token denomination | "aepix" |
| `initial_annual_mint_amount` | string | Annual emission rate at the start of the schedule | 10.527B EPIX |
| `annual_reduction_rate` | string | Annual reduction percentage | 0.25 (25%) |
| `block_time_seconds` | uint64 | Expected block time, used to work out the blocks per year | 6 seconds |
| `max_supply` | string | Ceiling on the total supply. Nothing is minted while the supply is at or above it | 42B EPIX |
| `community_pool_rate` | string | Community pool allocation | 0.02 (2%) |
| `staking_rewards_rate` | string | Staking rewards allocation | 0.98 (98%) |
| `min_validator_self_delegation` | string | Minimum self-delegation to create a validator | 1,000,000 EPIX |

### Parameter Format Notes

- Amounts are in extended precision (multiply by 10^18)
- Rates are decimal strings (e.g., "0.25" for 25%)
- All eight parameters must be included in every proposal. `MsgUpdateParams` replaces the whole parameter set, and a parameter left out of the JSON is read as zero.
- The chain rejects a proposal where `initial_annual_mint_amount`, `max_supply`, `min_validator_self_delegation` or `block_time_seconds` is zero, where `initial_annual_mint_amount` is larger than `max_supply`, or where `mint_denom` differs from the current one.
- Zero is a valid value for `annual_reduction_rate` (no decay) and `community_pool_rate`, so the chain cannot tell when one of these was left out. Check them by hand before you submit.
- Copy the current values from `epixd query epixmint params` and change only the fields you mean to change.

### How Block Time Affects Emission

EpixMint mints a fixed amount per block. It does not look at block timestamps and does not measure how fast blocks are really made. The only input is the `block_time_seconds` parameter.

#### 1. **The Math**
```
Blocks Per Year  = 31,536,000 seconds ÷ block_time_seconds
Years Elapsed    = blocks made so far ÷ Blocks Per Year
Annual Rate      = initial_annual_mint_amount × (1 - annual_reduction_rate)^Years Elapsed
Tokens Per Block = Annual Rate ÷ Blocks Per Year

At the genesis rate of 10.527B EPIX per year:
6-second blocks: 10.527B ÷ 5,256,000 = ~2,002 EPIX per block
2-second blocks: 10.527B ÷ 15,768,000 = ~667 EPIX per block
```

The rate falls a little with every block, for 20 schedule years. After that it stays at about 33.4M EPIX per year until `max_supply` is reached.

#### 2. **What a `block_time_seconds` Change Does**

**Example: Changing from 6 seconds to 2 seconds**
- **Before**: 5,256,000 blocks per year
- **After**: 15,768,000 blocks per year (3x more blocks)
- **Result**: Each block mints a third of what it minted before, so the annual rate is the same right before and right after the change

The change does not move the chain along the schedule. When the parameter changes, the module stores the years elapsed at that height (the emission anchor) and counts the blocks after it with the new blocks per year. This applies from v0.7.6. Before v0.7.6 a change would have recounted all past blocks with the new block time and moved the chain to a different point of the decay curve.

#### 3. **What It Does Not Do**
- It does not follow the real block time. If validators make blocks faster or slower than `block_time_seconds` says, the chain mints more or less per real year by the same ratio, and the yearly reductions arrive earlier or later.
- Changing `block_time_seconds` does not change how fast blocks are made. That is set by the validators' consensus settings (`timeout_commit`). Change both together: agree on the new block time with validators, and set `block_time_seconds` to match.
- The chain accepts any value from 1 to 31,536,000. A value that does not match the real block time, for example 6000 typed for 6, makes every block mint 1000 times less or more than intended. Check the value before voting.

## Creating a Governance Proposal

### 1. Proposal Structure

Create a JSON file with the following structure:

```json
{
  "messages": [
    {
      "@type": "/epixmint.v1.MsgUpdateParams",
      "authority": "epix10d07y265gmmuvt4z0w9aw880jnsr700j0fas3g",
      "params": {
        "mint_denom": "aepix",
        "initial_annual_mint_amount": "10527000000000000000000000000",
        "annual_reduction_rate": "0.250000000000000000",
        "block_time_seconds": 6,
        "max_supply": "42000000000000000000000000000",
        "community_pool_rate": "0.020000000000000000",
        "staking_rewards_rate": "0.980000000000000000",
        "min_validator_self_delegation": "1000000000000000000000000"
      }
    }
  ],
  "metadata": "Update EpixMint Parameters",
  "deposit": "10000000000000000000000aepix",
  "title": "Your Proposal Title",
  "summary": "Detailed description of the changes and rationale"
}
```

### 2. Key Components

- **@type**: Must be `/epixmint.v1.MsgUpdateParams`
- **authority**: Governance module address (fixed)
- **params**: All eight EpixMint parameters. Copy the ones you do not want to change from `epixd query epixmint params`.
- **deposit**: Minimum 10,000 EPIX in extended precision
- **title**: Clear, descriptive title
- **summary**: Detailed explanation of changes

## Submitting the Proposal

### 1. Prerequisites

- Ensure you have a funded account
- Know your chain ID
- Have the proposal JSON file ready

### 2. Get Chain Information

```bash
# Check chain ID
epixd status | jq -r '.NodeInfo.network'

# Check your account balance
epixd query bank balances $(epixd keys show validator -a --keyring-backend test)

# List available keys
epixd keys list --keyring-backend test
```

### 3. Submit Command

```bash
epixd tx gov submit-proposal docs/your-proposal.json \
  --from <key-name> \
  --chain-id <chain-id> \
  --gas auto \
  --gas-adjustment 1.5 \
  --fees 1000000000000000000aepix \
  --keyring-backend test
```

**Example:**
```bash
epixd tx gov submit-proposal docs/epixmint-governance-proposal-example.json \
  --from validator \
  --chain-id epix_1916-1 \
  --gas auto \
  --gas-adjustment 1.5 \
  --fees 1000000000000000000aepix \
  --keyring-backend test
```

## Funding the Proposal

After submission, proposals need funding to enter the voting period.

### 1. Find Your Proposal

```bash
# List all proposals
epixd query gov proposals --chain-id <chain-id>

# Check specific proposal
epixd query gov proposal <proposal-id> --chain-id <chain-id>
```

### 2. Fund the Proposal

```bash
epixd tx gov deposit <proposal-id> 10000000000000000000000aepix \
  --from <key-name> \
  --chain-id <chain-id> \
  --gas auto \
  --gas-adjustment 1.5 \
  --fees 1000000000000000000aepix \
  --keyring-backend test
```

## Voting Process

Once funded, the proposal enters the voting period.

### 1. Vote on Proposal

```bash
epixd tx gov vote <proposal-id> <vote-option> \
  --from <key-name> \
  --chain-id <chain-id> \
  --gas auto \
  --gas-adjustment 1.5 \
  --fees 1000000000000000000aepix \
  --keyring-backend test
```

**Vote Options:**
- `yes` - Support the proposal
- `no` - Oppose the proposal
- `abstain` - Abstain from voting
- `no_with_veto` - Oppose with veto (burns deposit if >33.4%)

### 2. Check Voting Status

```bash
# Check proposal status
epixd query gov proposal <proposal-id> --chain-id <chain-id>

# Check tally
epixd query gov tally <proposal-id> --chain-id <chain-id>
```

## Example: Changing Block Time

Here is a complete example of changing `block_time_seconds` from 6 to 2. It only changes how much is minted per block. Validators change the real block time in their node settings.

### 1. Create Proposal File

Save as `docs/block-time-proposal.json`:

```json
{
  "messages": [
    {
      "@type": "/epixmint.v1.MsgUpdateParams",
      "authority": "epix10d07y265gmmuvt4z0w9aw880jnsr700j0fas3g",
      "params": {
        "mint_denom": "aepix",
        "initial_annual_mint_amount": "10527000000000000000000000000",
        "annual_reduction_rate": "0.250000000000000000",
        "block_time_seconds": 2,
        "max_supply": "42000000000000000000000000000",
        "community_pool_rate": "0.020000000000000000",
        "staking_rewards_rate": "0.980000000000000000",
        "min_validator_self_delegation": "1000000000000000000000000"
      }
    }
  ],
  "metadata": "Update Block Time to 2 Seconds",
  "deposit": "10000000000000000000000aepix",
  "title": "Update Block Time to 2 Seconds",
  "summary": "Set block_time_seconds to 2 so the emission per block matches the new 2 second block time that validators are moving to."
}
```

### 2. Submit and Fund

```bash
# Submit
epixd tx gov submit-proposal docs/block-time-proposal.json \
  --from YOUR_WALLET \
  --chain-id epix_1916-1 \
  --gas auto \
  --gas-adjustment 1.5 \
  --fees 1000000000000000000aepix \
  --keyring-backend YOUR_KEY

# Fund (replace 1 with actual proposal ID)
epixd tx gov deposit 1 10000000000000000000000aepix \
  --from YOUR_WALLET \
  --chain-id epix_1916-1 \
  --gas auto \
  --gas-adjustment 1.5 \
  --fees 1000000000000000000aepix \
  --keyring-backend YOUR_KEY

# Vote
epixd tx gov vote 1 yes \
  --from YOUR_WALLET \
  --chain-id epix_1916-1 \
  --gas auto \
  --gas-adjustment 1.5 \
  --fees 1000000000000000000aepix \
  --keyring-backend YOUR_KEY
```

## Troubleshooting

### Common Errors

1. **Chain ID Mismatch**
   ```
   Error: signature verification failed; please verify account number and chain-id
   ```
   **Solution:** Use correct chain ID from `epixd status | jq -r '.NodeInfo.network'`

2. **Insufficient Funds**
   ```
   Error: insufficient funds
   ```
   **Solution:** Ensure account has enough balance for deposit + fees

3. **Invalid Parameters**
   ```
   Error: invalid parameter value
   ```
   **Solution:** Check parameter formats and ensure all required fields are included

### Getting Help

- Check proposal status: `epixd query gov proposal <id>`
- View transaction details: `epixd query tx <hash>`
- Check account info: `epixd query auth account <address>`

## Best Practices

1. **Test First**: Test proposals on testnets before mainnet
2. **Clear Communication**: Provide detailed rationale in proposal summary
3. **Community Engagement**: Discuss proposals with community before submission
4. **Parameter Validation**: Double-check all parameter values and formats
5. **Timing**: Consider voting periods and community availability

---

For more information about EpixChain governance, see the [Cosmos SDK Governance Documentation](https://docs.cosmos.network/main/modules/gov).
