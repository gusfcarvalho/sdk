// Copyright (C) ConfigHub, Inc.
// SPDX-License-Identifier: MIT

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type NestedStruct struct {
	Key string
	Val int
}

type TestStruct struct {
	Name        string
	Version     int
	Tags        []string
	Metadata    map[string]string
	Nested      NestedStruct
	NestedPtr   *NestedStruct
	SliceStruct []NestedStruct
}

func TestCheckConflicts(t *testing.T) {
	tests := []struct {
		name          string
		desired       *TestStruct
		latest        *TestStruct
		ignored       []string
		expectedPaths []string
	}{
		{
			name:          "NoConflicts_Equal",
			desired:       &TestStruct{Name: "foo", Version: 1},
			latest:        &TestStruct{Name: "foo", Version: 1},
			expectedPaths: nil,
		},
		{
			name:          "Conflict_RootField",
			desired:       &TestStruct{Name: "foo", Version: 1},
			latest:        &TestStruct{Name: "bar", Version: 1},
			expectedPaths: []string{"Name"},
		},
		{
			name:          "NoConflict_IgnoredField",
			desired:       &TestStruct{Name: "foo", Version: 1},
			latest:        &TestStruct{Name: "foo", Version: 2},
			ignored:       []string{"Version"},
			expectedPaths: nil,
		},
		{
			name:          "Conflict_NestedStruct",
			desired:       &TestStruct{Nested: NestedStruct{Key: "k1", Val: 10}},
			latest:        &TestStruct{Nested: NestedStruct{Key: "k1", Val: 20}},
			expectedPaths: []string{"Nested.Val"},
		},
		{
			name:          "Conflict_NestedPtr",
			desired:       &TestStruct{NestedPtr: &NestedStruct{Key: "k1", Val: 10}},
			latest:        &TestStruct{NestedPtr: &NestedStruct{Key: "k1", Val: 20}},
			expectedPaths: []string{"NestedPtr.Val"},
		},
		{
			name:          "Conflict_SliceLength",
			desired:       &TestStruct{Tags: []string{"a", "b"}},
			latest:        &TestStruct{Tags: []string{"a"}},
			expectedPaths: []string{"Tags"},
		},
		{
			name:          "Conflict_SliceElement",
			desired:       &TestStruct{Tags: []string{"a", "b"}},
			latest:        &TestStruct{Tags: []string{"a", "c"}},
			expectedPaths: []string{"Tags[1]"},
		},
		{
			name: "Conflict_MapValue",
			desired: &TestStruct{Metadata: map[string]string{
				"env": "prod",
				"app": "api",
			}},
			latest: &TestStruct{Metadata: map[string]string{
				"env": "dev",
				"app": "api",
			}},
			expectedPaths: []string{"Metadata.env"},
		},
		{
			name: "NoConflict_MapMissingKeyInLatest",
			desired: &TestStruct{Metadata: map[string]string{
				"env": "prod",
				"new": "val",
			}},
			latest: &TestStruct{Metadata: map[string]string{
				"env": "prod",
			}},
			// If key is missing in latest, it's a new addition, not a conflict?
			// Logic: if !val2.IsValid() { continue }
			// So adding a key is NOT a conflict.
			expectedPaths: nil,
		},
		{
			name: "Conflict_SliceStructElement",
			desired: &TestStruct{SliceStruct: []NestedStruct{
				{Key: "k1", Val: 1},
			}},
			latest: &TestStruct{SliceStruct: []NestedStruct{
				{Key: "k1", Val: 2},
			}},
			expectedPaths: []string{"SliceStruct[0].Val"},
		},
		{
			name:          "Conflict_SliceValues_Diff",
			desired:       &TestStruct{Tags: []string{"x", "y"}},
			latest:        &TestStruct{Tags: []string{"a", "b"}},
			expectedPaths: []string{"Tags[0]", "Tags[1]"},
		},
		{
			name: "NoConflict_MapAddition_WithExistingData",
			desired: &TestStruct{Metadata: map[string]string{
				"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4", "k5": "v5",
				"k6": "new",
			}},
			latest: &TestStruct{Metadata: map[string]string{
				"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4", "k5": "v5",
			}},
			expectedPaths: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conflicts, err := CheckConflicts(tc.desired, tc.latest, tc.ignored)
			assert.NoError(t, err)
			assert.ElementsMatch(t, tc.expectedPaths, conflicts)
		})
	}
}

func TestMergeChanges(t *testing.T) {
	tests := []struct {
		name     string
		desired  *TestStruct
		latest   *TestStruct
		ignored  []string
		expected *TestStruct
	}{
		{
			name:     "Merge_Version",
			desired:  &TestStruct{Name: "foo", Version: 1},
			latest:   &TestStruct{Name: "foo", Version: 2},
			ignored:  []string{"Version"},
			expected: &TestStruct{Name: "foo", Version: 2},
		},
		{
			name:     "Merge_MultipleIgnored",
			desired:  &TestStruct{Name: "foo", Version: 1, Tags: []string{"a"}},
			latest:   &TestStruct{Name: "foo", Version: 2, Tags: []string{"b"}},
			ignored:  []string{"Version", "Tags"},
			expected: &TestStruct{Name: "foo", Version: 2, Tags: []string{"b"}},
		},
		{
			name:     "Merge_NoChangesNeeded",
			desired:  &TestStruct{Name: "foo", Version: 1},
			latest:   &TestStruct{Name: "foo", Version: 1},
			ignored:  []string{"Version"},
			expected: &TestStruct{Name: "foo", Version: 1},
		},
		{
			name:     "Merge_SliceValues_Diff",
			desired:  &TestStruct{Name: "foo", Version: 1, Tags: []string{"x", "y"}},
			latest:   &TestStruct{Name: "foo", Version: 2, Tags: []string{"a", "b"}},
			ignored:  []string{"Version"},
			expected: &TestStruct{Name: "foo", Version: 2, Tags: []string{"x", "y"}},
		},
		{
			name: "Merge_MapAddition",
			desired: &TestStruct{
				Name:    "foo",
				Version: 1,
				Metadata: map[string]string{
					"k1":  "v1",
					"new": "val",
				},
			},
			latest: &TestStruct{
				Name:    "foo",
				Version: 2,
				Metadata: map[string]string{
					"k1": "v1",
				},
			},
			ignored: []string{"Version"},
			expected: &TestStruct{
				Name:    "foo",
				Version: 2,
				Metadata: map[string]string{
					"k1":  "v1",
					"new": "val",
				},
			},
		},
		{
			name:     "Merge_IgnoredComplexField",
			desired:  &TestStruct{Name: "foo", Version: 1, Tags: []string{"x"}},
			latest:   &TestStruct{Name: "foo", Version: 2, Tags: []string{"a"}},
			ignored:  []string{"Version", "Tags"},
			expected: &TestStruct{Name: "foo", Version: 2, Tags: []string{"a"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			merged, err := MergeChanges(tc.desired, tc.latest, tc.ignored)
			assert.NoError(t, err)
			assert.Equal(t, tc.expected, merged)
		})
	}
}
