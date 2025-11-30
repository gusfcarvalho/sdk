// Copyright (C) ConfigHub, Inc.
// SPDX-License-Identifier: MIT

package main

import (
	"reflect"
	"testing"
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
	Age         int
}

func TestCheckConflicts(t *testing.T) {
	tests := []struct {
		name          string
		desired       *TestStruct
		latest        *TestStruct
		original      *TestStruct
		ignored       []string
		expectedPaths []string
	}{
		{
			name:          "NoConflicts_Equal",
			desired:       &TestStruct{Name: "foo", Version: 1},
			latest:        &TestStruct{Name: "foo", Version: 1},
			original:      &TestStruct{Name: "foo", Version: 1},
			expectedPaths: nil,
		},
		{
			name:          "NoConflict_ServerChanged_UserUnchanged",
			desired:       &TestStruct{Name: "foo", Version: 1},
			latest:        &TestStruct{Name: "bar", Version: 1},
			original:      &TestStruct{Name: "foo", Version: 1},
			expectedPaths: nil, // 3-way merge: Server change accepted
		},
		{
			name:          "Conflict_RootField_BothChanged",
			desired:       &TestStruct{Name: "baz", Version: 1},
			latest:        &TestStruct{Name: "bar", Version: 1},
			original:      &TestStruct{Name: "foo", Version: 1},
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

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CheckConflicts(tt.desired, tt.latest, &tt.original, tt.ignored)
			if err != nil {
				t.Errorf("CheckConflicts() error = %v", err)
				return
			}
			if !reflect.DeepEqual(got, tt.expectedPaths) {
				t.Errorf("CheckConflicts() = %v, want %v", got, tt.expectedPaths)
			}
		})
	}
}

func TestMergeChanges(t *testing.T) {
	tests := []struct {
		name     string
		desired  *TestStruct
		latest   *TestStruct
		original *TestStruct
		ignored  []string
		expected *TestStruct
		wantErr  bool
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
		{
			name: "Merge_3Way_AdoptsServerChange",
			desired: &TestStruct{
				Name: "original", // User kept original
				Age:  20,         // User changed Age
			},
			latest: &TestStruct{
				Name: "server_changed", // Server changed Name
				Age:  10,               // Server kept original Age
			},
			original: &TestStruct{
				Name: "original",
				Age:  10,
			},
			expected: &TestStruct{
				Name: "server_changed", // Adopted from latest
				Age:  20,               // Kept from desired
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			merged, err := MergeChanges(tc.desired, tc.latest, &tc.original, tc.ignored)
			if (err != nil) != tc.wantErr {
				t.Errorf("MergeChanges() error = %v, wantErr %v", err, tc.wantErr)
				return
			}
			// For maps, DeepEqual order doesn't matter, which is good
			if !reflect.DeepEqual(merged, tc.expected) {
				t.Errorf("MergeChanges() = %+v, want %+v", merged, tc.expected)
			}
		})
	}
}
