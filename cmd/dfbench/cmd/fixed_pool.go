/*
 *     Copyright 2026 The Dragonfly Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/fixedpool/contract"
	"github.com/dragonflyoss/perf-tests/pkg/fixedpool/dataset"
	"github.com/dragonflyoss/perf-tests/pkg/fixedpool/plan"
	"github.com/dragonflyoss/perf-tests/pkg/fixedpool/target"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var fixedPoolCmd = &cobra.Command{
	Use:           "fixed-pool",
	Short:         "Benchmark a fixed, identifiable object pool",
	Args:          fixedPoolNoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var fixedPoolDataCmd = &cobra.Command{
	Use:           "data",
	Short:         "Generate a deterministic dataset independently of load settings",
	Args:          fixedPoolNoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cleanup, err := newFixedPoolContext(cmd)
		if err != nil {
			return finishFixedPool(cmd, err)
		}
		defer cleanup()
		started := time.Now()
		_, _ = fmt.Fprintln(os.Stdout, "Preparing a new fixed dataset.")
		result, err := dataset.Prepare(ctx, cfg.FixedPool.Data)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			return finishFixedPool(cmd, err)
		}
		_, _ = fmt.Fprintf(os.Stdout,
			"Data generated: B=%d N=%d manifest=%q sha256=%s elapsed_ms=%d\n",
			cfg.FixedPool.Data.Size, cfg.FixedPool.Data.Count, result.ManifestPath, result.ManifestSHA256,
			time.Since(started).Milliseconds(),
		)
		return nil
	},
}

var fixedPoolPlanCmd = &cobra.Command{
	Use:           "plan",
	Short:         "Generate reusable access plans from a dataset manifest",
	Args:          fixedPoolNoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cleanup, err := newFixedPoolContext(cmd)
		if err != nil {
			return finishFixedPool(cmd, err)
		}
		defer cleanup()
		started := time.Now()
		_, _ = fmt.Fprintln(os.Stdout, "Preparing access plan from the manifest only.")
		result, err := plan.Prepare(ctx, cfg.FixedPool.Plan)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			return finishFixedPool(cmd, err)
		}
		_, _ = fmt.Fprintf(os.Stdout,
			"Plan generated: MANIFEST=%q sha256=%s B=%d N=%d R=%d W=%d "+
				"regions_per_object=%d regions=%d planned_bytes=%s excluded_tail_bytes=%s "+
				"PLAN=%q sha256=%s elapsed_ms=%d\n",
			cfg.FixedPool.Plan.ManifestPath, result.Plan.ManifestSHA256, result.ObjectSize, result.ObjectCount,
			result.Plan.RangeBytes, result.Plan.WorkerCount, result.Plan.RegionsPerObject, result.Plan.RegionCount,
			result.PlannedBytes, result.ExcludedTailBytes, result.Path, result.SHA256,
			time.Since(started).Milliseconds(),
		)
		return nil
	},
}

var fixedPoolSeedCacheCmd = &cobra.Command{
	Use:           "seed-cache",
	Short:         "Prepare manifest objects through a Dragonfly proxy using full GET requests",
	Args:          fixedPoolNoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cleanup, err := newFixedPoolContext(cmd)
		if err != nil {
			return finishFixedPool(cmd, err)
		}
		defer cleanup()
		started := time.Now()
		result, err := target.Prepare(ctx, cfg.FixedPool.SeedCache)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			return finishFixedPool(cmd, err)
		}
		_, _ = fmt.Fprintf(os.Stdout,
			"Seed prepared: MANIFEST=%q sha256=%s objects=%d source=%q target=%s elapsed_ms=%d\n",
			cfg.FixedPool.SeedCache.Manifest, result.ManifestSHA256, result.ObjectCount, result.SourceBaseURL,
			cfg.FixedPool.SeedCache.Proxy, time.Since(started).Milliseconds(),
		)
		return nil
	},
}

func fixedPoolNoArgs(cmd *cobra.Command, args []string) error {
	return finishFixedPool(cmd, contract.Tag(contract.InputInvalid, cobra.NoArgs(cmd, args)))
}

func finishFixedPool(cmd *cobra.Command, err error) error {
	if err != nil {
		logrus.Errorf("%s: %s: %v", cmd.CommandPath(), contract.ErrorCode(err), err)
	}
	return err
}

func newFixedPoolContext(cmd *cobra.Command) (context.Context, context.CancelFunc, error) {
	timeoutSet := cmd.Flags().Changed("timeout")
	if timeoutSet && cfg.Timeout <= 0 {
		return nil, nil, contract.Tag(contract.InputInvalid, fmt.Errorf("timeout must be positive"))
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	if !timeoutSet {
		return ctx, stop, nil
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	return ctx, func() {
		cancel()
		stop()
	}, nil
}

func init() {
	fixedPoolCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return finishFixedPool(cmd, contract.Tag(contract.InputInvalid, err))
	})
	flags := fixedPoolDataCmd.Flags()
	flags.StringVar(&cfg.FixedPool.Data.Root, "root", cfg.FixedPool.Data.Root, "Required output directory")
	flags.Uint64Var(&cfg.FixedPool.Data.Size, "size", cfg.FixedPool.Data.Size, "Required positive object size in bytes")
	flags.Uint64Var(&cfg.FixedPool.Data.Count, "count", cfg.FixedPool.Data.Count, "Required positive object count")
	flags.Uint64Var(&cfg.FixedPool.Data.GenerationWorkers, "generation-workers", cfg.FixedPool.Data.GenerationWorkers, "Positive generation concurrency")
	if err := viper.BindPFlags(flags); err != nil {
		panic(fmt.Errorf("bind fixed-pool data flags to viper: %w", err))
	}
	fixedPoolCmd.AddCommand(fixedPoolDataCmd)

	flags = fixedPoolPlanCmd.Flags()
	flags.StringVar(&cfg.FixedPool.Plan.ManifestPath, "manifest", cfg.FixedPool.Plan.ManifestPath, "Required dataset manifest path")
	flags.StringVar(&cfg.FixedPool.Plan.Directory, "out", cfg.FixedPool.Plan.Directory, "Required plan output directory")
	flags.Uint64Var(&cfg.FixedPool.Plan.RangeBytes, "range", cfg.FixedPool.Plan.RangeBytes, "Required positive request size in bytes")
	flags.Uint64Var(&cfg.FixedPool.Plan.Workers, "workers", cfg.FixedPool.Plan.Workers, "Number of load-generator shards")
	if err := viper.BindPFlags(flags); err != nil {
		panic(fmt.Errorf("bind fixed-pool plan flags to viper: %w", err))
	}
	fixedPoolCmd.AddCommand(fixedPoolPlanCmd)

	flags = fixedPoolSeedCacheCmd.Flags()
	flags.StringVar(&cfg.FixedPool.SeedCache.Manifest, "manifest", cfg.FixedPool.SeedCache.Manifest, "Required dataset manifest path")
	flags.StringVar(&cfg.FixedPool.SeedCache.SourceBaseURL, "source-base-url", cfg.FixedPool.SeedCache.SourceBaseURL, "Required HTTP source base URL")
	flags.StringVar(&cfg.FixedPool.SeedCache.Proxy, "proxy", cfg.FixedPool.SeedCache.Proxy, "Required Dragonfly HTTP proxy origin")
	flags.Uint64Var(&cfg.FixedPool.SeedCache.Concurrency, "concurrency", cfg.FixedPool.SeedCache.Concurrency, "Maximum concurrent object requests")
	flags.Uint64Var(&cfg.FixedPool.SeedCache.RequestTimeoutMS, "request-timeout-ms", cfg.FixedPool.SeedCache.RequestTimeoutMS, "Full GET timeout in milliseconds")
	if err := viper.BindPFlags(flags); err != nil {
		panic(fmt.Errorf("bind fixed-pool seed-cache flags to viper: %w", err))
	}
	fixedPoolCmd.AddCommand(fixedPoolSeedCacheCmd)
}
