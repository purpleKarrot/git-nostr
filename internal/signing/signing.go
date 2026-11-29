// SPDX-License-Identifier: ISC

package signing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"git-nostr.dev/internal/git"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/keyer"
	"fiatjaf.com/nostr/nip19"
	"fiatjaf.com/nostr/nip46"
	"fiatjaf.com/nostr/nip49"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"golang.org/x/term"
)

const secretKeyEnv = "NOSTR_SECRET_KEY"
const clientKeyEnv = "NOSTR_CLIENT_KEY"
const bunkerPrefix = "bunker://"

// The credential password holds either a canonical hex secret key or a JSON bunkerCredential.
const signerCredentialURL = "https://git-nostr.invalid/signing"
const signerCredentialUsername = "signer"

type bunkerCredential struct {
	BunkerURL string `json:"bunker_url"`
	ClientKey string `json:"client_key"`
}

var (
	errNoTerminal             = errors.New("an interactive terminal is required to enter a Nostr credential")
	errInvalidSavedCredential = errors.New("invalid saved Nostr signing credential")
	errInvalidBunkerURL       = errors.New("invalid Nostr bunker URL")
	errInvalidClientKey       = errors.New("NOSTR_CLIENT_KEY contains an invalid signing key")
)

// Load uses the environment credential, restores a saved signer, or prompts on first use.
func Load(ctx context.Context) (nostr.Signer, error) {
	if credential, ok := os.LookupEnv(secretKeyEnv); ok {
		if strings.HasPrefix(credential, bunkerPrefix) {
			return connectEnvironmentBunker(ctx, credential)
		}
		secret, err := localSecret(credential)
		if err != nil {
			return nil, err
		}
		return keyer.NewPlainKeySigner(secret), nil
	}

	saved, err := git.LookupCredential(ctx, signerCredentialURL, signerCredentialUsername)
	if err != nil {
		return nil, err
	}
	if saved != nil {
		return restoreSigner(ctx, *saved)
	}
	return promptSigner(ctx)
}

func connectEnvironmentBunker(ctx context.Context, credential string) (nostr.Signer, error) {
	if !nip46.IsValidBunkerURL(credential) {
		return nil, errInvalidBunkerURL
	}

	var clientKey nostr.SecretKey
	if value := os.Getenv(clientKeyEnv); value != "" {
		var ok bool
		clientKey, ok = plainSecret(value)
		if !ok {
			return nil, errInvalidClientKey
		}
	}
	return connectBunker(ctx, credential, clientKey)
}

// restoreSigner loads a canonical local key or a saved bunker pairing.
func restoreSigner(ctx context.Context, saved string) (nostr.Signer, error) {
	if strings.HasPrefix(saved, "{") {
		var bunker bunkerCredential
		if json.Unmarshal([]byte(saved), &bunker) != nil || !nip46.IsValidBunkerURL(bunker.BunkerURL) {
			return nil, errInvalidSavedCredential
		}
		if clientKey, ok := canonicalSecret(bunker.ClientKey); ok {
			return connectBunker(ctx, bunker.BunkerURL, clientKey)
		}
	} else if secret, ok := canonicalSecret(saved); ok {
		return keyer.NewPlainKeySigner(secret), nil
	}
	return nil, errInvalidSavedCredential
}

// promptSigner reads and saves a first-use credential through the terminal and Git helper.
func promptSigner(ctx context.Context) (nostr.Signer, error) {
	input, err := readHidden("Nostr signing credential (nsec, hex, ncryptsec, or bunker URL): ")
	if errors.Is(err, errNoTerminal) {
		return nil, errors.New("no saved Nostr signing credential; set NOSTR_SECRET_KEY or run a signing command in a terminal")
	}
	if err != nil {
		return nil, err
	}
	signer, stored, err := newSignerCredential(ctx, strings.TrimSpace(input))
	if err != nil {
		return nil, err
	}
	saveErr := git.SaveCredential(ctx, signerCredentialURL, signerCredentialUsername, stored)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if saveErr != nil {
		fmt.Fprintln(os.Stderr, "Nostr signing credential could not be saved; you may be prompted again next time.")
	}
	return signer, nil
}

func newSignerCredential(ctx context.Context, input string) (nostr.Signer, string, error) {
	if !strings.HasPrefix(input, bunkerPrefix) {
		secret, err := localSecret(input)
		if err != nil {
			return nil, "", err
		}
		return keyer.NewPlainKeySigner(secret), secret.Hex(), nil
	}
	if !nip46.IsValidBunkerURL(input) {
		return nil, "", errInvalidBunkerURL
	}
	clientKey := nostr.Generate()
	if !validSecret(clientKey) {
		return nil, "", errInvalidClientKey
	}
	signer, err := connectBunker(ctx, input, clientKey)
	if err != nil {
		return nil, "", err
	}
	encoded, err := json.Marshal(bunkerCredential{BunkerURL: input, ClientKey: clientKey.Hex()})
	return signer, string(encoded), err
}

// localSecret validates a local signing key, decrypting NIP-49 input once.
func localSecret(credential string) (nostr.SecretKey, error) {
	if strings.HasPrefix(strings.ToLower(credential), "ncryptsec1") {
		// The pinned decoder assumes a complete 91-byte NIP-49 payload.
		const encodedLength = len("ncryptsec1") + (91*8+4)/5 + 6
		if len(credential) != encodedLength {
			return nostr.SecretKey{}, errors.New("invalid ncryptsec")
		}
		passphrase, err := readHidden("Nostr key password: ")
		if err != nil {
			return nostr.SecretKey{}, err
		}
		secret, err := nip49.Decrypt(credential, passphrase)
		if err != nil || !validSecret(secret) {
			return nostr.SecretKey{}, errors.New("could not decrypt a valid signing key")
		}
		return secret, nil
	}
	secret, ok := plainSecret(credential)
	if !ok {
		return nostr.SecretKey{}, errors.New("invalid Nostr signing key")
	}
	return secret, nil
}

func plainSecret(value string) (nostr.SecretKey, bool) {
	if prefix, decoded, err := nip19.Decode(value); err == nil && prefix == "nsec" {
		secret := decoded.(nostr.SecretKey)
		return secret, validSecret(secret)
	}
	return hexSecret(value)
}

// validSecret reports whether the key is a nonzero secp256k1 scalar in range.
func validSecret(secret nostr.SecretKey) bool {
	var scalar secp256k1.ModNScalar
	return scalar.SetBytes((*[32]byte)(&secret)) == 0 && !scalar.IsZero()
}

func hexSecret(value string) (nostr.SecretKey, bool) {
	secret, err := nostr.SecretKeyFromHex(value)
	return secret, err == nil && validSecret(secret)
}

func canonicalSecret(value string) (nostr.SecretKey, bool) {
	secret, ok := hexSecret(value)
	return secret, ok && secret.Hex() == value
}

// connectBunker opens a remote signing session with a validated URL and optional client key.
func connectBunker(ctx context.Context, credential string, clientKey nostr.SecretKey) (nostr.Signer, error) {
	options := keyer.SignerOptions{
		BunkerClientSecretKey: clientKey,
		BunkerAuthHandler: func(url string) {
			fmt.Fprintln(os.Stderr, "Authorize the Nostr signer at", url)
		},
	}

	session, cancel := context.WithCancel(ctx)
	timeout := time.AfterFunc(30*time.Second, cancel)
	pool := nostr.NewPool()
	pool.Context = session
	remote, err := keyer.New(session, pool, credential, &options)
	if !timeout.Stop() || err != nil || session.Err() != nil {
		cancel()
		pool.Close("bunker connection failed")
		return nil, errors.New("could not connect to the configured Nostr bunker")
	}
	context.AfterFunc(session, func() {
		pool.Close("bunker session ended")
	})
	return remote, nil
}

// readHidden prompts on stderr and reads from the controlling terminal without echo.
func readHidden(prompt string) (string, error) {
	device := "/dev/tty"
	if runtime.GOOS == "windows" {
		device = "CONIN$"
	}
	terminal, err := os.Open(device)
	if err != nil {
		return "", errNoTerminal
	}
	defer terminal.Close()
	fmt.Fprint(os.Stderr, prompt)
	password, err := term.ReadPassword(int(terminal.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", errors.New("could not read hidden input from the terminal")
	}
	return string(password), nil
}
