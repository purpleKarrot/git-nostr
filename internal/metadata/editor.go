// SPDX-License-Identifier: ISC

// Package metadata edits the public metadata of a Nostr repository.
package metadata

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"github.com/BurntSushi/toml"

	"git-nostr.dev/internal/relay"
)

type document struct {
	Name        string   `toml:"name"`
	Description string   `toml:"description"`
	Web         []string `toml:"web"`
	Clone       []string `toml:"clone"`
	Relays      []string `toml:"relays"`
	Upstream    string   `toml:"upstream"`
	Hashtags    []string `toml:"hashtags"`
}

const editorInstructions = `# Keep all seven keys. Use "" to clear text and [] to clear a list.
# Put clone URLs in the order you want Git to try them.
# List the relays you will monitor for patches and issues.
# Keep push-only URLs in local Git config. After cloning, set one with:
# git nostr set-push-url <url>

`

// Edit opens the repository metadata in the configured Git editor and returns
// a draft with the edited values. It preserves the repository ID and unrelated
// announcement tags. If validation fails, the error gives the path to the
// saved edit.
func Edit(ctx context.Context, repo *walter.Repository, initial nip34.Repository) (nip34.Repository, error) {
	file, err := os.CreateTemp("", "git-nostr.dev-*.toml")
	if err != nil {
		return nip34.Repository{}, err
	}

	path := file.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(path)
		}
	}()

	before := initDocument(initial)
	if _, err := file.WriteString(editorInstructions); err != nil {
		return nip34.Repository{}, fmt.Errorf("write repository metadata: %w", errors.Join(err, file.Close()))
	}
	if err := errors.Join(toml.NewEncoder(file).Encode(before), file.Close()); err != nil {
		return nip34.Repository{}, fmt.Errorf("write repository metadata: %w", err)
	}

	if err := repo.EditFile(ctx, path); err != nil {
		return nip34.Repository{}, fmt.Errorf("run Git editor: %w", err)
	}

	after, err := readDocument(path)
	if err != nil {
		keep = true
		return nip34.Repository{}, fmt.Errorf("invalid repository metadata in %s: %w", path, err)
	}

	return applyDocument(initial, before, after), nil
}

func initDocument(repo nip34.Repository) document {
	doc := document{
		Name:        repo.Name,
		Description: repo.Description,
		Web:         append([]string{}, repo.Web...),
		Clone:       append([]string{}, repo.Clone...),
		Relays:      append([]string{}, repo.Relays...),
		Hashtags:    []string{},
	}
	if tag := repo.Tags.Find("u"); len(tag) >= 2 {
		doc.Upstream = tag[1]
	}
	for tag := range repo.Tags.FindAll("t") {
		if len(tag) >= 2 {
			doc.Hashtags = append(doc.Hashtags, tag[1])
		}
	}
	return doc
}

func readDocument(path string) (document, error) {
	var doc document
	meta, err := toml.DecodeFile(path, &doc)
	if err != nil {
		return document{}, err
	}
	if unknown := meta.Undecoded(); len(unknown) != 0 {
		return document{}, fmt.Errorf("unknown field %q", unknown[0])
	}
	for _, key := range []string{"name", "description", "web", "clone", "relays", "upstream", "hashtags"} {
		if !meta.IsDefined(key) {
			return document{}, fmt.Errorf("missing field %q", key)
		}
	}
	for _, url := range doc.Relays {
		if !relay.ValidURL(url) {
			return document{}, fmt.Errorf("invalid relay URL %q", url)
		}
	}
	return doc, nil
}

func applyDocument(repo nip34.Repository, before, after document) nip34.Repository {
	repo.Name, repo.Description = after.Name, after.Description
	if !slices.Equal(before.Web, after.Web) {
		repo.Web = after.Web
	}
	if !slices.Equal(before.Clone, after.Clone) {
		repo.Clone = after.Clone
	}
	if !slices.Equal(before.Relays, after.Relays) {
		repo.Relays = after.Relays
	}
	if before.Upstream != after.Upstream {
		repo.Tags = slices.DeleteFunc(slices.Clone(repo.Tags), func(tag nostr.Tag) bool {
			return len(tag) > 0 && tag[0] == "u"
		})
		if after.Upstream != "" {
			repo.Tags = append(repo.Tags, nostr.Tag{"u", after.Upstream})
		}
	}
	if !slices.Equal(before.Hashtags, after.Hashtags) {
		repo.Tags = slices.DeleteFunc(slices.Clone(repo.Tags), func(tag nostr.Tag) bool {
			return len(tag) > 0 && tag[0] == "t"
		})
		for _, hashtag := range after.Hashtags {
			repo.Tags = append(repo.Tags, nostr.Tag{"t", hashtag})
		}
	}
	return repo
}
