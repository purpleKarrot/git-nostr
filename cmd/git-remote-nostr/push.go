// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
	"git-nostr.dev/repository"

	"fiatjaf.com/nostr"
)

func pushRefs(ctx context.Context, t *transport, refspecs []string) error {
	destinations := make([]string, 0, len(refspecs))
	for _, spec := range refspecs {
		if spec == "" || strings.ContainsAny(spec, " \t") {
			return errors.New("invalid push request")
		}
		_, ref, ok := strings.Cut(spec, ":")
		if !ok || !strings.HasPrefix(ref, "refs/") {
			return fmt.Errorf("invalid push refspec %q", spec)
		}
		destinations = append(destinations, ref)
	}
	if t.source == nil {
		return errors.New("push requested before endpoint selection")
	}
	if t.source.ReadOnly {
		return errors.New("Nostr event URLs are fetch-only")
	}
	if t.endpoint == "" {
		return errors.New("push requested before endpoint selection")
	}
	options := git.PushOptions{Output: t.output, DryRun: t.dryRun, Atomic: t.atomic}
	preparedRefspecs := make([]string, 0, len(refspecs))
	revisions := make(map[string]pushedRevision)
	for i, spec := range refspecs {
		ref := destinations[i]
		if id, leased := t.leases[ref]; leased {
			options.Leases = append(options.Leases, ref+":"+id)
			// A forced refspec would override the lease in the nested push.
			spec = strings.TrimPrefix(spec, "+")
		}
		if !t.dryRun {
			var revision pushedRevision
			spec, revision = prepareRevision(ctx, spec)
			if len(revision.pointers) != 0 {
				revisions[ref] = revision
			}
		}
		preparedRefspecs = append(preparedRefspecs, spec)
	}
	if !t.dryRun {
		if err := authorizePush(ctx, t); err != nil {
			return err
		}
	}
	out, pushErr := git.PushNetworkRefs(ctx, t.endpoint, preparedRefspecs, options)
	statuses := pushStatuses(out)
	changed := false
	for _, ref := range destinations {
		status := statuses[ref]
		changed = changed || status.changed
		if status.reply == "" {
			status.reply = "error " + ref + " native Git did not report a status"
		}
		if _, err := fmt.Fprintln(t.out, status.reply); err != nil {
			return err
		}
	}
	if pushErr != nil {
		fmt.Fprintln(os.Stderr, pushErr)
	}
	if changed && !t.dryRun {
		refs, err := git.RemoteRefs(ctx, t.endpoint)
		if err != nil {
			err = fmt.Errorf("read hosted refs: %w", err)
		} else {
			err = publish.State(ctx, t.client.WithRelays(t.source.Relays), t.signer, t.source.Address.Identifier, refs)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Git accepted ref updates; Nostr repository state publication failed: %v\n", err)
		}
		for _, ref := range destinations {
			if revision, ok := revisions[ref]; ok && statuses[ref].changed {
				publishRevisions(ctx, t, t.signer, ref, revision)
			}
		}
	}
	_, err := fmt.Fprintln(t.out)
	return err
}

func authorizePush(ctx context.Context, t *transport) error {
	if t.signer == nil {
		signer, err := signing.Load(ctx)
		if err != nil {
			return fmt.Errorf("authorize push: %w", err)
		}
		t.signer = signer
	}
	pubkey, err := t.signer.GetPublicKey(ctx)
	if err != nil {
		return fmt.Errorf("authorize push: %w", err)
	}
	if pubkey != t.source.Address.PublicKey {
		return errors.New("authorize push: the Nostr signer must own the repository announcement")
	}

	return nil
}

func publishRevisions(ctx context.Context, t *transport, signer nostr.Signer, destination string, revision pushedRevision) {
	pubkey, err := signer.GetPublicKey(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Git accepted %s; could not get the PR revision signer's public key: %v\n", destination, err)
		return
	}
	seen := make(map[nostr.ID]bool)
	for _, value := range revision.pointers {
		target, err := resolve.PullRequest(ctx, value, t.client)
		if err == nil {
			if seen[target.EventID] {
				continue
			}
			seen[target.EventID] = true
			var pr repository.PullRequest
			pr, err = target.CheckUpdate(ctx, pubkey, t.client)
			if err == nil {
				err = publish.Revision(ctx, signer, pr, target.Address, target.Repository, revision.commit, t.endpoint, t.client)
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Git accepted %s; PR revision for %s at %s was not fully published: %v\n",
				destination, value, revision.commit, err)
		}
	}
}

type pushStatus struct {
	reply   string
	changed bool
}

func pushStatuses(out []byte) map[string]pushStatus {
	statuses := make(map[string]pushStatus)
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		_, ref, ok := strings.Cut(fields[1], ":")
		if !ok {
			continue
		}
		switch fields[0] {
		case "!":
			statuses[ref] = pushStatus{reply: "error " + ref + " " + fields[2]}
		case " ", "+", "-", "*", "=":
			statuses[ref] = pushStatus{reply: "ok " + ref, changed: fields[0] != "="}
		}
	}
	return statuses
}

type pushedRevision struct {
	commit   string
	pointers []string
}

func prepareRevision(ctx context.Context, spec string) (string, pushedRevision) {
	source, force := strings.CutPrefix(spec, "+")
	ref, destination, _ := strings.Cut(source, ":")
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok || !strings.HasPrefix(destination, "refs/heads/") {
		return spec, pushedRevision{}
	}
	pointers, err := git.PullRequestAssociations(ctx, branch)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read PR associations for %s: %v\n", branch, err)
	}
	if len(pointers) == 0 {
		return spec, pushedRevision{}
	}
	commit, err := git.ResolveCommit(ctx, ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve associated branch %s: %v\n", branch, err)
		return spec, pushedRevision{}
	}
	pinned := commit + ":" + destination
	if force {
		pinned = "+" + pinned
	}
	return pinned, pushedRevision{commit: commit, pointers: pointers}
}
