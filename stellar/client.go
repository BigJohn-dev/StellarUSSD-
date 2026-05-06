package stellar

import (
	"context"
	"fmt"
	"strconv"

	"github.com/stellar/go-stellar-sdk/clients/horizonclient"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/txnbuild"
)

// Network constants
const (
	NetworkTestnet = "testnet"
	NetworkMainnet = "mainnet"
)

// Client wraps the Horizon client for the StellarUSSD gateway.
type Client struct {
	horizon    *horizonclient.Client
	networkStr string // used for transaction signing
}

// NewClient creates a Stellar client for the given network.
func NewClient(stellarNetwork string) *Client {
	var hc *horizonclient.Client
	var ns string

	if stellarNetwork == NetworkMainnet {
		hc = horizonclient.DefaultPublicNetClient
		ns = network.PublicNetworkPassphrase
	} else {
		hc = horizonclient.DefaultTestNetClient
		ns = network.TestNetworkPassphrase
	}

	return &Client{
		horizon:    hc,
		networkStr: ns,
	}
}

// GetBalance returns formatted XLM and non-native asset balances for a given public key.
func (c *Client) GetBalance(ctx context.Context, publicKey string) (string, error) {
	accountReq := horizonclient.AccountRequest{AccountID: publicKey}
	account, err := c.horizon.AccountDetail(accountReq)
	if err != nil {
		hErr, ok := err.(*horizonclient.Error)
		if ok && hErr.Problem.Status == 404 {
			return "Account not funded yet.", nil
		}
		return "", fmt.Errorf("failed to get account details: %w", err)
	}

	var balancesStr string
	for _, b := range account.Balances {
		if b.Asset.Type == "native" {
			balancesStr += fmt.Sprintf("XLM: %s\n", b.Balance)
		} else {
			balancesStr += fmt.Sprintf("%s: %s\n", b.Asset.Code, b.Balance)
		}
	}

	if balancesStr == "" {
		return "No balances found.", nil
	}
	return balancesStr, nil
}

// SendXLM signs and broadcasts a payment from senderSeed -> destinationAddress.
// Returns the transaction hash on success.
func (c *Client) SendXLM(ctx context.Context, senderSeed, destinationAddress string, amount float64) (string, error) {
	kp, err := keypair.ParseFull(senderSeed)
	if err != nil {
		return "", fmt.Errorf("invalid sender seed: %w", err)
	}

	// Load sender account for sequence number
	accountReq := horizonclient.AccountRequest{AccountID: kp.Address()}
	sourceAccount, err := c.horizon.AccountDetail(accountReq)
	if err != nil {
		return "", fmt.Errorf("failed to load sender account: %w", err)
	}

	amountStr := strconv.FormatFloat(amount, 'f', 7, 64)

	tx, err := txnbuild.NewTransaction(
		txnbuild.TransactionParams{
			SourceAccount:        &sourceAccount,
			IncrementSequenceNum: true,
			Operations: []txnbuild.Operation{
				&txnbuild.Payment{
					Destination: destinationAddress,
					Asset:       txnbuild.NativeAsset{},
					Amount:      amountStr,
				},
			},
			BaseFee: txnbuild.MinBaseFee,
			Preconditions: txnbuild.Preconditions{
				TimeBounds: txnbuild.NewInfiniteTimeout(),
			},
		},
	)
	if err != nil {
		return "", fmt.Errorf("failed to build transaction: %w", err)
	}

	tx, err = tx.Sign(c.networkStr, kp)
	if err != nil {
		return "", fmt.Errorf("failed to sign transaction: %w", err)
	}

	resp, err := c.horizon.SubmitTransaction(tx)
	if err != nil {
		return "", fmt.Errorf("failed to submit transaction: %w", err)
	}

	return resp.Hash, nil
}

// CreateAccount generates a new random Stellar keypair.
// Returns (publicKey, secretSeed, error).
func CreateAccount() (string, string, error) {
	kp, err := keypair.Random()
	if err != nil {
		return "", "", err
	}
	return kp.Address(), kp.Seed(), nil
}
