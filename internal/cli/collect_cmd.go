package cli

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/snapshots"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// runCollect reads one allowlisted cluster's usage and writes the snapshot
// to stdout, --output-file, or a registry (--publish host/repository:tag),
// for the push topology (ADR 0003, 0038): the run that plans reads it with a
// snapshot source and needs no access to the cluster. Only the
// configuration's registries are kept; their tags are resolved with their
// credentials. Exit 0 when complete, 60 when the snapshot is incomplete (it
// is still written, so consumers fail closed instead of using an old one).
func runCollect(b Binary, args []string, rt Runtime) int {
	var c common
	var cluster, publish, source string
	fs := newFlagSet("collect", rt)
	c.register(fs, rt)
	fs.StringVar(&cluster, "cluster", "", "allowlisted cluster to read (usually inCluster: true)")
	fs.StringVar(&publish, "publish", "", "push the snapshot as an OCI artifact to host/repository:tag")
	fs.StringVar(&source, "source", "kubernetes", "kubernetes (workloads) or helm (release history, ADR 0007)")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	ref, err := collectArgs(c, cluster, publish, source)
	if err != nil {
		writeLine(rt.Stderr, "collect: "+err.Error())
		return ExitUsage
	}
	log, err := newLogger(c, rt)
	if err != nil {
		writeLine(rt.Stderr, "collect: "+err.Error())
		return ExitUsage
	}
	res := validateConfig(b, c, rt, "")
	if res.Report.Failed() {
		_ = writeReport(c, rt, res.Report)
		return res.Report.ExitCode
	}
	uc := newUsageCollector(rt.context(), b, c, rt, res.File, clock.ReferenceTime(rt.Clock), log)
	snap, cerr := collectCluster(uc, cluster, source, log)
	if code := emitSnapshot(c, rt, uc, ref, snap, log); code != ExitOK {
		return code
	}
	if cerr != nil {
		log.Error("usage collection incomplete; consumers will fail closed", "cluster", cluster, logging.Err(cerr))
		return ExitRegistry
	}
	return ExitOK
}

// collectArgs checks the flags; ref is zero without --publish.
func collectArgs(c common, cluster, publish, source string) (snapshots.Ref, error) {
	if c.config == "" || cluster == "" || (source != "kubernetes" && source != "helm") {
		return snapshots.Ref{}, errors.New("--config and --cluster are required; --source is kubernetes or helm")
	}
	if publish == "" {
		return snapshots.Ref{}, nil
	}
	ref, err := snapshots.ParseRef(publish)
	if err != nil {
		return snapshots.Ref{}, fmt.Errorf("--publish: %w", err)
	}
	return ref, nil
}

// collectCluster reads one cluster for `collect` (no last-snapshot reuse:
// an exported snapshot always reflects this run).
func collectCluster(uc *usageCollector, name, source string, log *slog.Logger) (usage.Snapshot, error) {
	cl, ok := uc.clusters[name]
	if !ok {
		return usage.Snapshot{Version: usage.SnapshotVersion, Source: name, CollectedAt: uc.now}, fmt.Errorf("cluster %s is not in the allowlist", name)
	}
	read := uc.read
	if source == "helm" {
		read = uc.readHelm
	}
	snap, err := read(cl)
	log.Info("cluster usage collected", "cluster", name, "complete", snap.Complete, "references", len(snap.References), "unresolved", len(snap.Unresolved))
	return snap, err
}

// emitSnapshot publishes the snapshot (ref set) or writes it to stdout or --output-file.
func emitSnapshot(c common, rt Runtime, uc *usageCollector, ref snapshots.Ref, snap usage.Snapshot, log *slog.Logger) int {
	if ref.Host != "" {
		store, err := uc.resolver.store(ref.Host)
		var dg string
		if err == nil {
			digest, perr := snapshots.Publish(uc.ctx, store, ref, snap)
			dg, err = string(digest), perr
		}
		if err != nil {
			log.Error("cannot publish the usage snapshot", "ref", ref.String(), logging.Err(err))
			return ExitInternal
		}
		log.Info("usage snapshot published", "cluster", snap.Source, "ref", ref.String(), "digest", dg, "complete", snap.Complete)
		return ExitOK
	}
	data, err := snapshots.Encode(snap)
	if err != nil {
		return ExitInternal
	}
	write := func(w io.Writer) error { _, err := w.Write(data); return err }
	if err := withOutput(c, func(fh *os.File) error { return write(fh) }, func() error { return write(rt.Stdout) }); err != nil {
		log.Error("cannot write the usage snapshot", logging.Err(err))
		return ExitInternal
	}
	return ExitOK
}
