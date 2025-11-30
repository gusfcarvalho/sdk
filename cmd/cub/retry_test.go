// Copyright (C) ConfigHub, Inc.
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// MockEntity simulates an entity like Space or Unit
type MockEntity struct {
	ID        string
	Version   int
	Value     string
	callCount int // Track number of update attempts on this entity instance
}

// MockResponse simulates an API response
type MockResponse struct {
	StatusCodeVal int
	Entity        *MockEntity
}

func TestUpdateWithRetry_Table(t *testing.T) {
	// Common fixtures
	errTransport := errors.New("network error")
	errFinal409 := fmt.Errorf("final error 409")
	errFetchFailed := errors.New("fetch failed")

	tests := []struct {
		name           string
		attempts       int
		current        *MockEntity
		latest         *MockEntity // returned by GetLatest
		latestErr      error       // returned by GetLatest
		checkConflicts func(desired, latest *MockEntity, original **MockEntity, ignored []string) ([]string, error)
		mergeChanges   func(desired, latest *MockEntity, original **MockEntity, ignored []string) (*MockEntity, error)
		doUpdate       func(curr *MockEntity) (*MockResponse, error)

		expectedResult    *MockEntity
		expectedErr       error
		expectedErrSubstr string
		expectedCalls     int
	}{
		{
			name:     "SuccessFirstTry",
			attempts: 3,
			current:  &MockEntity{ID: "1", Version: 1, Value: "foo"},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				curr.callCount++
				return &MockResponse{StatusCodeVal: 200, Entity: &MockEntity{ID: "1", Version: 2, Value: "bar"}}, nil
			},
			expectedResult: &MockEntity{ID: "1", Version: 2, Value: "bar"},
			expectedCalls:  1,
		},
		{
			name:     "TransportError",
			attempts: 3,
			current:  &MockEntity{ID: "1"},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				curr.callCount++
				return nil, errTransport
			},
			expectedErr:   errTransport,
			expectedCalls: 1,
		},
		{
			name:     "ConflictThenSuccess",
			attempts: 3,
			current:  &MockEntity{ID: "1", Version: 1, Value: "desired", callCount: 0},
			latest:   &MockEntity{ID: "1", Version: 2, Value: "original", callCount: 0},
			checkConflicts: func(d, l *MockEntity, o **MockEntity, i []string) ([]string, error) {
				// Simulate no semantic conflict to allow retry
				return nil, nil
			},
			mergeChanges: func(d, l *MockEntity, o **MockEntity, i []string) (*MockEntity, error) {
				res := *d
				res.Version = l.Version
				return &res, nil
			},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				// Logic moved to closure below
				return nil, nil
			},
			expectedResult: &MockEntity{ID: "1", Version: 2, Value: "desired", callCount: 0},
			expectedCalls:  2,
		},
		{
			name:     "SemanticConflict",
			attempts: 3,
			current:  &MockEntity{ID: "1", Version: 1, Value: "bar"},
			latest:   &MockEntity{ID: "1", Version: 2, Value: "baz"},
			checkConflicts: func(d, l *MockEntity, o **MockEntity, i []string) ([]string, error) {
				return []string{"Value"}, nil
			},
			mergeChanges: func(d, l *MockEntity, o **MockEntity, i []string) (*MockEntity, error) {
				return nil, nil
			},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				return &MockResponse{StatusCodeVal: 409}, nil
			},
			expectedErrSubstr: "conflicting changes",
			expectedCalls:     1,
		},
		{
			name:     "MaxRetriesExceeded",
			attempts: 2,
			current:  &MockEntity{ID: "1", Version: 1, Value: "foo"},
			latest:   &MockEntity{ID: "1", Version: 2, Value: "foo"},
			checkConflicts: func(d, l *MockEntity, o **MockEntity, i []string) ([]string, error) {
				return nil, nil
			},
			mergeChanges: func(d, l *MockEntity, o **MockEntity, i []string) (*MockEntity, error) {
				res := *d
				res.Version = l.Version + 1 // Simulate version bump on server again
				return &res, nil
			},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				return &MockResponse{StatusCodeVal: 409}, nil
			},
			expectedErrSubstr: "update failed after 2 attempts",
			expectedErr:       errFinal409,
			expectedCalls:     2,
		},
		{
			name:      "FetchLatestFailed",
			attempts:  3,
			current:   &MockEntity{ID: "1", Version: 1},
			latestErr: errFetchFailed,
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				return &MockResponse{StatusCodeVal: 409}, nil
			},
			expectedErrSubstr: "failed to fetch latest",
			expectedCalls:     1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			totalCalls := 0

			retryer := OptimisticLockRetryer[*MockEntity, *MockResponse]{
				Attempts: tc.attempts,
				Current:  tc.current,
				DoUpdate: func(curr *MockEntity) (*MockResponse, error) {
					totalCalls++
					// Special handling for ConflictThenSuccess
					if tc.name == "ConflictThenSuccess" {
						if totalCalls == 1 {
							return &MockResponse{StatusCodeVal: 409}, nil
						}
						if curr.Version != 2 {
							return nil, fmt.Errorf("expected version 2, got %d", curr.Version)
						}
						return &MockResponse{StatusCodeVal: 200, Entity: curr}, nil
					}
					return tc.doUpdate(curr)
				},
				IsConflict: func(res *MockResponse, err error) bool {
					return res != nil && res.StatusCodeVal == 409
				},
				GetLatest: func() (*MockEntity, error) {
					return tc.latest, tc.latestErr
				},
				CheckConflicts: tc.checkConflicts,
				MergeChanges:   tc.mergeChanges,
				IsSuccess: func(res *MockResponse) bool {
					return res != nil && res.StatusCodeVal == 200
				},
				GetResult: func(res *MockResponse) *MockEntity {
					return res.Entity
				},
				GetError: func(res *MockResponse, err error) error {
					if err != nil {
						return err
					}
					if res.StatusCodeVal == 409 {
						return errFinal409
					}
					return fmt.Errorf("api error: %d", res.StatusCodeVal)
				},
				LogFunc: func(format string, args ...any) {},
			}

			result, err := retryer.UpdateWithRetry()

			if tc.expectedErr != nil {
				assert.ErrorIs(t, err, tc.expectedErr)
			} else if tc.expectedErrSubstr != "" {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectedErrSubstr)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedResult, result)
			}

			if tc.expectedCalls > 0 {
				assert.Equal(t, tc.expectedCalls, totalCalls, "unexpected number of calls")
			}
		})
	}
}
