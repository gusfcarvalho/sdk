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
		checkConflicts func(desired, latest *MockEntity, ignored []string) ([]string, error)
		mergeChanges   func(desired, latest *MockEntity, ignored []string) (*MockEntity, error)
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
			current:  &MockEntity{ID: "1", Version: 1, Value: "desired"},
			latest:   &MockEntity{ID: "1", Version: 2, Value: "original"},
			checkConflicts: func(d, l *MockEntity, i []string) ([]string, error) {
				return nil, nil
			},
			mergeChanges: func(d, l *MockEntity, i []string) (*MockEntity, error) {
				// Return a NEW object with updated version
				return &MockEntity{ID: "1", Version: 2, Value: "desired"}, nil
			},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				// Note: curr.CallCount is updated by the test runner wrapper
				if curr.callCount == 1 {
					// First attempt
					if curr.Version != 1 {
						return nil, fmt.Errorf("attempt 1: expected version 1, got %d", curr.Version)
					}
					return &MockResponse{StatusCodeVal: 409}, nil
				}
				if curr.callCount == 2 {
					// Second attempt
					// This fails if curr is not the merged object (Version 2)
					if curr.Version != 2 {
						return nil, fmt.Errorf("attempt 2: expected version 2, got %d (pointer: %p)", curr.Version, curr)
					}
					return &MockResponse{StatusCodeVal: 200, Entity: &MockEntity{ID: "1", Version: 3, Value: "desired"}}, nil
				}
				return nil, fmt.Errorf("too many calls: %d", curr.callCount)
			},
			expectedResult: &MockEntity{ID: "1", Version: 3, Value: "desired"},
			expectedCalls:  2,
		},
		{
			name:     "MaxRetriesExceeded",
			attempts: 2,
			current:  &MockEntity{ID: "1", Version: 1},
			latest:   &MockEntity{ID: "1", Version: 2},
			checkConflicts: func(d, l *MockEntity, i []string) ([]string, error) {
				return nil, nil
			},
			mergeChanges: func(d, l *MockEntity, i []string) (*MockEntity, error) {
				return l, nil
			},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				curr.callCount++
				return &MockResponse{StatusCodeVal: 409}, nil
			},
			expectedErr:   errFinal409,
			expectedCalls: 2,
		},
		{
			name:     "SemanticConflict",
			attempts: 3,
			current:  &MockEntity{ID: "1", Version: 1},
			latest:   &MockEntity{ID: "1", Version: 2},
			checkConflicts: func(d, l *MockEntity, i []string) ([]string, error) {
				return []string{"Value"}, nil
			},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				curr.callCount++
				return &MockResponse{StatusCodeVal: 409}, nil
			},
			expectedErrSubstr: "update failed due to conflicting changes",
			expectedCalls:     1,
		},
		{
			name:     "GetLatestFails",
			attempts: 3,
			current:  &MockEntity{ID: "1", Version: 1},
			doUpdate: func(curr *MockEntity) (*MockResponse, error) {
				curr.callCount++
				return &MockResponse{StatusCodeVal: 409}, nil
			},
			latestErr:         errFetchFailed,
			expectedErrSubstr: "failed to fetch latest",
			expectedCalls:     1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Because Current is modified (replaced) during the loop in the real code,
			// we track call count on the *initial* struct for the test via closure or external var.
			// HOWEVER, since UpdateWithRetry replaces 'current' with 'merged',
			// we need a way to track total calls.
			// The simplest way is using a closure-captured counter in the doUpdate mock,
			// or updating the *passed* entity if it's a pointer (which it is).
			// Note: When 'current' is replaced by 'merged', 'curr.callCount' on the NEW object starts at 0.
			// So we need an external counter for the test case scope to verify TOTAL calls.

			totalCalls := 0

			retryer := OptimisticLockRetryer[*MockEntity, *MockResponse]{
				Attempts: tc.attempts,
				Current:  tc.current,
				DoUpdate: func(curr *MockEntity) (*MockResponse, error) {
					totalCalls++
					// We also update the entity's internal counter to help the test logic verify state if needed
					curr.callCount = totalCalls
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
