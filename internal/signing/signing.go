// SPDX-License-Identifier: ISC

// Package signing loads the explicitly configured Nostr signing identity.
package signing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/keyer"
	"fiatjaf.com/nostr/nip19"
	"fiatjaf.com/nostr/nip46"
	"fiatjaf.com/nostr/nip49"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"golang.org/x/term"
)

const secretKeyEnv = "NOSTR_SECRET_KEY"

// Load loads a signer for the lifetime of ctx, prompting for an encrypted key once.
func Load(ctx context.Context) (nostr.Signer, error) {
	return load(ctx, os.Getenv(secretKeyEnv), os.Getenv("NOSTR_CLIENT_KEY"), terminalPassword)
}

func load(ctx context.Context, credential, clientKey string, password func() (string, error)) (nostr.Signer, error) {
	switch {
	case credential == "":
		return nil, errors.New("set NOSTR_SECRET_KEY to an nsec, hex key, ncryptsec, or bunker URL")
	case strings.HasPrefix(credential, "bunker://"):
		return connectBunker(ctx, credential, clientKey)
	case strings.HasPrefix(strings.ToLower(credential), "ncryptsec1"):
		// The pinned decoder assumes a complete 91-byte NIP-49 payload.
		const encodedLength = len("ncryptsec1") + (91*8+4)/5 + 6
		if len(credential) != encodedLength {
			return nil, errors.New("NOSTR_SECRET_KEY contains an invalid ncryptsec")
		}
		passphrase, err := password()
		if err != nil {
			return nil, err
		}
		secret, err := nip49.Decrypt(credential, passphrase)
		if err != nil || !validSecret(secret) {
			return nil, errors.New("could not decrypt a valid key from NOSTR_SECRET_KEY")
		}
		return keyer.NewPlainKeySigner(secret), nil
	default:
		secret, ok := plainSecret(credential)
		if !ok {
			return nil, errors.New("NOSTR_SECRET_KEY contains an invalid signing key")
		}
		return keyer.NewPlainKeySigner(secret), nil
	}
}

func plainSecret(value string) (nostr.SecretKey, bool) {
	if prefix, decoded, err := nip19.Decode(value); err == nil && prefix == "nsec" {
		secret := decoded.(nostr.SecretKey)
		return secret, validSecret(secret)
	}
	secret, err := nostr.SecretKeyFromHex(value)
	return secret, err == nil && validSecret(secret)
}

func validSecret(secret nostr.SecretKey) bool {
	var scalar secp256k1.ModNScalar
	return scalar.SetBytes((*[32]byte)(&secret)) == 0 && !scalar.IsZero()
}

func connectBunker(ctx context.Context, credential, clientKey string) (nostr.Signer, error) {
	if !nip46.IsValidBunkerURL(credential) {
		return nil, errors.New("NOSTR_SECRET_KEY contains an invalid bunker URL")
	}
	options := keyer.SignerOptions{
		BunkerAuthHandler: func(url string) {
			fmt.Fprintln(os.Stderr, "Authorize the Nostr signer at", url)
		},
	}
	if clientKey != "" {
		secret, ok := plainSecret(clientKey)
		if !ok {
			return nil, errors.New("NOSTR_CLIENT_KEY contains an invalid signing key")
		}
		options.BunkerClientSecretKey = secret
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

func terminalPassword() (string, error) {
	device := "/dev/tty"
	if runtime.GOOS == "windows" {
		device = "CONIN$"
	}
	terminal, err := os.Open(device)
	if err != nil {
		return "", errors.New("an interactive terminal is required to unlock NOSTR_SECRET_KEY")
	}
	defer terminal.Close()
	fmt.Fprint(os.Stderr, "Nostr key password: ")
	password, err := term.ReadPassword(int(terminal.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", errors.New("could not read the Nostr key password from the terminal")
	}
	return string(password), nil
}
