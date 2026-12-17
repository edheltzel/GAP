package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"regexp"
	"slices"
)

type gapRecoveryConflict struct{ path string }

func (e *gapRecoveryConflict) Error() string {
	return "Publication conflicted with a concurrent edit. Inspect the live destination and " + e.path + " in the affected root."
}

const gapMaxSteps = 512

func gapReceiptName(id string) string { return "v2~" + hex.EncodeToString([]byte(id)) + ".json" }

func legacyGapReceipt(dir *os.Root, name string) (gapMutationReceipt, error) {
	if _, err := dir.Lstat(name); err != nil {
		return gapMutationReceipt{}, err
	}
	f, e := dir.Open(".")
	if e != nil {
		return gapMutationReceipt{}, e
	}
	defer f.Close()
	for {
		batch, e := f.Readdirnames(128)
		if slices.Contains(batch, name) {
			return loadGapReceipt(dir, name)
		}
		if e == io.EOF {
			return gapMutationReceipt{}, os.ErrNotExist
		}
		if e != nil {
			return gapMutationReceipt{}, e
		}
	}
}

var errMutationUncertain = errors.New("step outcome cannot be established")
var gapRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{16,64}$`)

type gapMutationRequest struct {
	Home, Source, Project, Profile, Operation, ID string
	Allowed, Confirm, Hooks                       bool
	Args                                          any
}

type gapMutationPlan struct {
	Preconditions []func(context.Context) error
	Inputs        gapInputs
	Transitions   map[string][2]string
	Cleanup       func()
	Expected      string
	Digest        func() (string, error)
	Result        func() (json.RawMessage, error)
	Steps         []gapMutationStep
}

type gapMutationStep struct {
	Name  string
	Apply func(context.Context) (bool, error)
}

type gapMutationReceipt struct {
	Key       string          `json:"argument_hash"`
	Before    string          `json:"before_digest"`
	After     string          `json:"after_digest"`
	State     string          `json:"mutation_state"`
	Mutated   bool            `json:"mutated"`
	Completed []string        `json:"completed_steps"`
	Remaining []string        `json:"remaining_steps"`
	InFlight  string          `json:"in_flight,omitempty"`
	Code      string          `json:"error_code,omitempty"`
	Message   string          `json:"message,omitempty"`
	Manual    bool            `json:"manual_review_required"`
	RetrySafe bool            `json:"retry_safe"`
	Data      json.RawMessage `json:"data,omitempty"`
	lookup    bool
}

func (r gapMutationReceipt) fail(code string, ambiguous bool) gapMutationReceipt {
	r.Code = code
	switch {
	case ambiguous:
		r.Code = "UNKNOWN_MUTATION_STATE"
		r.State = "unknown"
		r.Manual = true
	case r.Mutated:
		r.Code = "PARTIAL_MUTATION"
		r.State = "partial"
		r.Manual = true
	}
	r.RetrySafe = !r.Manual
	return r
}

func mutateErrorCode(err error) string {
	var e *axiError
	if errors.As(err, &e) {
		return e.Code
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "DEADLINE_EXCEEDED"
	}
	return codeIO
}

func executeGapMutation(ctx context.Context, req gapMutationRequest, preflight func(context.Context) (gapMutationPlan, error)) gapMutationReceipt {
	r := gapMutationReceipt{State: "not_started", Completed: []string{}, Remaining: []string{}}
	if !req.Allowed {
		return r.fail("READ_ONLY_SERVER", false)
	}
	if !req.Confirm || !gapRequestID.MatchString(req.ID) || !slices.Contains([]string{"sync", "update", "add", "restore", "doctor"}, req.Operation) {
		return r.fail(codeValidation, false)
	}
	if ctx.Err() != nil {
		return r.fail("DEADLINE_EXCEEDED", false)
	}
	release, err := waitMutationLock(ctx, func() (func(), error) { return tryLockGapMutations(req.Home) })
	if err != nil {
		if ctx.Err() != nil {
			return r.fail("DEADLINE_EXCEEDED", false)
		}
		return r.fail("MUTATION_CONFLICT", false)
	}
	defer release()

	raw, err := json.Marshal([]any{req.Source, req.Project, req.Profile, req.Operation, req.Hooks, req.Args})
	if err != nil {
		return r.fail(codeValidation, false)
	}
	r.Key = fmt.Sprintf("%x", sha256.Sum256(raw))
	filename := gapReceiptName(req.ID)
	_, markerErr := os.Lstat(refSavePath(req.Home))
	pending := !os.IsNotExist(markerErr)
	if pending {
		r.Message = "Cannot start a mutation until the local ref save is checked. Reopen gap tui before retrying."
	} else if pendingSkills(req.Home) {
		pending = true
		r.Message = "An interrupted skill update needs local recovery before another change."
	}
	dir, err := gapJournal(req.Home, false)
	if err != nil && !os.IsNotExist(err) {
		r.lookup = true
		return r.fail(codeIO, pending)
	}
	if dir != nil {
		defer dir.Close()
		old, err := loadGapReceipt(dir, filename)
		if os.IsNotExist(err) {
			old, err = legacyGapReceipt(dir, req.ID+".json")
		}
		if err == nil {
			if old.Key != r.Key {
				r.Message = ""
				return r.fail("IDEMPOTENCY_CONFLICT", false)
			}
			if old.State == "writes_complete" {
				old.State = "committed"
				old.Code = codeIncomplete
				old.Manual = true
				old.Message = "Managed writes completed. Receipt finalization was interrupted."
				return old
			}
			if old.InFlight != "" {
				old = old.fail("", true)
			} else if old.Code == "" && old.State != "committed" {

				old = old.fail(codeIncomplete, false)
			}
			return old
		}
		if !os.IsNotExist(err) {
			r.lookup = true
			return r.fail("", true)
		}
	}
	if pending {
		return r.fail("MUTATION_CONFLICT", false)
	}
	plan, err := preflight(ctx)
	if plan.Cleanup != nil {
		defer plan.Cleanup()
	}
	if err != nil {
		var issue *axiError
		if errors.As(err, &issue) && issue.Code == codeUntrusted {
			r.Message = issue.Message
		}
		return r.fail(mutateErrorCode(err), false)
	}
	if len(plan.Steps) > gapMaxSteps {
		r.Message = fmt.Sprintf("Selection exceeds %d durable steps; use smaller explicit selections or the local CLI.", gapMaxSteps)
		return r.fail(codeValidation, false)
	}
	if plan.Digest == nil {
		return r.fail(codeValidation, false)
	}
	for _, s := range plan.Steps {
		if s.Apply == nil || s.Name == "" || len(s.Name) > 200 || slices.Contains(r.Remaining, s.Name) {
			return r.fail(codeValidation, false)
		}
		r.Remaining = append(r.Remaining, s.Name)
	}
	r.Before, err = plan.Digest()
	if err != nil || r.Before == "" {
		return r.fail(codeIO, false)
	}
	if r.Before != plan.Expected {
		return r.fail("MUTATION_CONFLICT", false)
	}
	r.After = r.Before
	if ctx.Err() != nil {
		return r.fail("DEADLINE_EXCEEDED", false)
	}
	if dir == nil {
		dir, err = gapJournal(req.Home, true)
		if err != nil {
			return r.fail(codeIO, false)
		}
		defer dir.Close()
	}
	if err = saveGapReceipt(dir, filename, r, true); err != nil {
		return r.fail(codeIO, false)
	}
	finish := func(out gapMutationReceipt) gapMutationReceipt {
		if saveGapReceipt(dir, filename, out, false) != nil {
			return out.fail("", true)
		}
		return out
	}
	check := func() error {
		for _, f := range plan.Preconditions {
			if err := f(ctx); err != nil {
				return err
			}
		}
		return nil
	}
	if err := check(); err != nil {
		return finish(r.fail(mutateErrorCode(err), false))
	}
	for _, step := range plan.Steps {
		if step.Name == "package ledger" || step.Name == "publication ledger" {
			if err := check(); err != nil {
				return finish(r.fail(mutateErrorCode(err), false))
			}
		}
		if err := ctx.Err(); err != nil {
			return finish(r.fail(mutateErrorCode(err), false))
		}
		d, err := plan.Digest()
		if err != nil || d != r.After {
			return finish(r.fail("MUTATION_CONFLICT", false))
		}
		r.InFlight = step.Name
		if err = saveGapReceipt(dir, filename, r, false); err != nil {
			return r.fail(codeIO, false)
		}
		if err := ctx.Err(); err != nil {
			r.InFlight = ""
			return finish(r.fail(mutateErrorCode(err), false))
		}
		changed, applyErr := step.Apply(ctx)
		r.Mutated = r.Mutated || changed
		var conflict *gapRecoveryConflict
		if errors.As(applyErr, &conflict) {
			r.Message = conflict.Error()
		}
		if errors.Is(applyErr, errMutationUncertain) {
			return finish(r.fail("", true))
		}
		r.InFlight = ""
		if applyErr == nil {
			r.Completed = append(r.Completed, step.Name)
			r.Remaining = r.Remaining[1:]
		}
		r.After, err = plan.Digest()
		if err != nil {
			return finish(r.fail("", true))
		}
		if applyErr == nil && plan.Inputs != nil {
			if transition, ok := plan.Transitions[step.Name]; ok {
				plan.Inputs[transition[0]] = transition[1]
			}
			if r.After != plan.Inputs.hash() {
				return finish(r.fail("MUTATION_CONFLICT", false))
			}
		}
		if applyErr != nil {

			return finish(r.fail(mutateErrorCode(applyErr), false))
		}
		if len(r.Remaining) == 0 {
			if err := check(); err != nil {
				return finish(r.fail(mutateErrorCode(err), false))
			}
			r.State = "writes_complete"
		}
		if err = saveGapReceipt(dir, filename, r, false); err != nil {
			return r.fail("", true)
		}
	}
	if plan.Result != nil {
		r.Data, err = plan.Result()
		encoded, e := json.Marshal(r)
		if err != nil || e != nil || !json.Valid(r.Data) || len(encoded) > (2<<20)-256 {
			r.Data = nil
			return finish(r.fail(codeIncomplete, false))
		}
	}
	r.State = "committed"
	return finish(r)
}

func gapJournal(home string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{".gap", "mcp", "operations"} {
		if create {
			if e := root.Mkdir(name, 0700); e == nil {
				if e = syncGapDir(root, "."); e != nil {
					root.Close()
					return nil, e
				}
			} else if !os.IsExist(e) {
				root.Close()
				return nil, e
			}
		}
		st, e := root.Lstat(name)
		if e != nil {
			root.Close()
			return nil, e
		}
		if !st.IsDir() || !gapOwnedFile(st) || st.Mode().Perm()&0022 != 0 {
			root.Close()
			return nil, errors.New("unsafe operations directory")
		}
		next, e := root.OpenRoot(name)
		root.Close()
		if e != nil {
			return nil, e
		}
		root = next
	}
	return root, nil
}

func loadGapReceipt(dir *os.Root, name string) (gapMutationReceipt, error) {
	var r gapMutationReceipt
	st, err := dir.Lstat(name)
	if err != nil {
		return r, err
	}
	if !st.Mode().IsRegular() || !gapOwnedFile(st) || st.Mode().Perm()&0077 != 0 || st.Size() > 2<<20 {
		return r, errors.New("unsafe receipt")
	}
	f, err := dir.Open(name)
	if err != nil {
		return r, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil || len(b) > 2<<20 {
		return r, errors.New("cannot read receipt")
	}
	err = json.Unmarshal(b, &r)
	return r, err
}

func saveGapReceipt(dir *os.Root, name string, r gapMutationReceipt, first bool) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	tmp := "." + hex.EncodeToString(id)
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if first {
		err = dir.Link(tmp, name)
	} else {
		err = dir.Rename(tmp, name)
	}
	if err != nil {
		return err
	}
	d, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
