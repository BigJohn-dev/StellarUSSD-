package stellar

import (
	"context"
	"fmt"
	"strconv"
	"strings"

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

// MaxTransferXLM is the per-transaction send limit to prevent accidental large transfers.
const MaxTransferXLM = 10_000.0

// Client wraps the Horizon client for the StellarUSSD gateway.
type Client struct {
	horizon    *horizonclient.Client
	networkStr string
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

	return &Client{horizon: hc, networkStr: ns}
}

// ValidateAddress checks if addr is a valid Stellar public key (checksum-verified).
func ValidateAddress(addr string) bool {
	_, err := keypair.ParseAddress(addr)
	return err == nil
}

// GetBalance returns formatted XLM and non-native asset balances for a given public key.
func (c *Client) GetBalance(ctx context.Context, publicKey string) (string, error) {
	accountReq := horizonclient.AccountRequest{AccountID: publicKey}
	account, err := c.horizon.AccountDetail(accountReq)
	if err != nil {
		if isNotFound(err) {
			return "Account not funded yet.", nil
		}
		return "", fmt.Errorf("get account details: %w", err)
	}

	var sb strings.Builder
	for _, b := range account.Balances {
		if b.Asset.Type == "native" {
			fmt.Fprintf(&sb, "XLM: %s\n", b.Balance)
		} else {
			fmt.Fprintf(&sb, "%s: %s\n", b.Asset.Code, b.Balance)
		}
	}

	if sb.Len() == 0 {
		return "No balances found.", nil
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

// SendXLM signs and broadcasts a payment from senderSeed to destinationAddress.
// Returns the transaction hash on success.
func (c *Client) SendXLM(ctx context.Context, senderSeed, destinationAddress string, amount float64) (string, error) {
	if amount <= 0 || amount > MaxTransferXLM {
		return "", fmt.Errorf("amount %.4f XLM is outside allowed range (0, %.0f]", amount, MaxTransferXLM)
	}

	if !ValidateAddress(destinationAddress) {
		return "", fmt.Errorf("invalid destination address: %q", destinationAddress)
	}

	kp, err := keypair.ParseFull(senderSeed)
	if err != nil {
		return "", fmt.Errorf("invalid sender seed: %w", err)
	}

	accountReq := horizonclient.AccountRequest{AccountID: kp.Address()}
	sourceAccount, err := c.horizon.AccountDetail(accountReq)
	if err != nil {
		if isNotFound(err) {
			return "", fmt.Errorf("sender account not funded on %s", c.networkStr)
		}
		return "", fmt.Errorf("load sender account: %w", err)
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
		return "", fmt.Errorf("build transaction: %w", err)
	}

	tx, err = tx.Sign(c.networkStr, kp)
	if err != nil {
		return "", fmt.Errorf("sign transaction: %w", err)
	}

	resp, err := c.horizon.SubmitTransaction(tx)
	if err != nil {
		return "", fmt.Errorf("submit transaction: %w", simplifyHorizonError(err))
	}

	return resp.Hash, nil
}

// CreateAccount generates a new random Stellar keypair.
// Returns (publicKey, secretSeed, error).
func CreateAccount() (string, string, error) {
	kp, err := keypair.Random()
	if err != nil {
		return "", "", fmt.Errorf("generate keypair: %w", err)
	}
	return kp.Address(), kp.Seed(), nil
}

// isNotFound returns true if the Horizon error is a 404.
func isNotFound(err error) bool {
	hErr, ok := err.(*horizonclient.Error)
	return ok && hErr.Problem.Status == 404
}

// simplifyHorizonError extracts a human-readable message from Horizon submit errors.
func simplifyHorizonError(err error) error {
	hErr, ok := err.(*horizonclient.Error)
	if !ok {
		return err
	}
	if detail := hErr.Problem.Detail; detail != "" {
		return fmt.Errorf("%s", detail)
	}
	return err
}
