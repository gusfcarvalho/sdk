// Copyright (C) ConfigHub, Inc.
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
)

// OptimisticLockRetryer holds the configuration for the UpdateWithRetry function.
type OptimisticLockRetryer[T any, R any] struct {
	// Max retry attempts (default: 1)
	Attempts int
	// The current state of the entity to update
	Current T

	// Optional: The original state of the entity before modification (for 3-way merge)
	Original *T

	// Required: The operation to perform
	DoUpdate func(current T) (R, error)
	// Required: Predicate to determine if the response represents a 409 Conflict
	IsConflict func(res R, err error) bool
	// Required: Function to fetch the latest version of the entity from the server
	GetLatest func() (T, error)
	// Required: Predicate to check if the response was successful
	IsSuccess func(res R) bool
	// Required: Helper to extract the success payload
	GetResult func(res R) T
	// Required: Helper to format the error on final failure
	GetError func(res R, err error) error

	// Optional: Logger for retry messages (e.g. fmt.Printf). If nil, no logging.
	LogFunc func(format string, args ...any)
	// Optional: Fields to ignore during conflict check (e.g., "Version")
	IgnoredFields []string

	// Optional: Custom conflict checking logic. Defaults to global CheckConflicts.
	CheckConflicts func(desired, latest T, original *T, ignoredFields []string) ([]string, error)
	// Optional: Custom merge logic. Defaults to global MergeChanges.
	MergeChanges func(desired, latest T, original *T, ignoredFields []string) (T, error)
}

// UpdateWithRetry performs an update operation with optimistic concurrency control.
// It handles 409 Conflict errors by fetching the latest version, checking for semantic conflicts,
// merging changes if safe, and retrying.
func (cfg *OptimisticLockRetryer[T, R]) UpdateWithRetry() (T, error) {
	var zero T
	if cfg.Attempts <= 0 {
		cfg.Attempts = 1
	}

	// Set defaults for conflict/merge logic if not provided
	if cfg.CheckConflicts == nil {
		cfg.CheckConflicts = CheckConflicts[T]
	}
	if cfg.MergeChanges == nil {
		cfg.MergeChanges = MergeChanges[T]
	}

	current := cfg.Current

	for i := 0; i < cfg.Attempts; i++ {
		res, err := cfg.DoUpdate(current)

		// 1. Handle Transport/Client errors immediately
		if err != nil {
			return zero, err
		}

		// 2. Success Case
		if cfg.IsSuccess(res) {
			return cfg.GetResult(res), nil
		}

		// 3. Conflict Case
		if cfg.IsConflict(res, err) {
			// Fail if max retries reached
			if i == cfg.Attempts-1 {
				return zero, cfg.GetError(res, err)
			}

			// Fetch latest
			latest, err := cfg.GetLatest()
			if err != nil {
				return zero, fmt.Errorf("conflict detected (409) but failed to fetch latest: %w", err)
			}

			// Check Semantic Conflicts
			conflicts, err := cfg.CheckConflicts(current, latest, cfg.Original, cfg.IgnoredFields)
			if err != nil {
				return zero, fmt.Errorf("failed to check conflicts: %w", err)
			}

			if len(conflicts) > 0 {
				return zero, fmt.Errorf("update failed due to conflicting changes on server in fields: %v", conflicts)
			}

			// Merge
			if cfg.LogFunc != nil {
				cfg.LogFunc("Conflict detected (409). Server version has changed but no conflicting fields. Merging and retrying... (Attempt %d/%d)\n", i+1, cfg.Attempts)
			}

			merged, err := cfg.MergeChanges(current, latest, cfg.Original, cfg.IgnoredFields)
			if err != nil {
				return zero, fmt.Errorf("failed to merge changes: %w", err)
			}

			current = merged
			continue
		}

		// 4. Other API Errors
		return zero, cfg.GetError(res, err)
	}

	return zero, fmt.Errorf("update failed after %d attempts", cfg.Attempts)
}
