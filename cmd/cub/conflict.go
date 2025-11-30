// Copyright (C) ConfigHub, Inc.
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// DeepCopy creates a deep copy of the given object using JSON serialization.
func DeepCopy[T any](src T) (T, error) {
	var dest T
	data, err := json.Marshal(src)
	if err != nil {
		return dest, fmt.Errorf("failed to marshal for deep copy: %w", err)
	}
	err = json.Unmarshal(data, &dest)
	if err != nil {
		return dest, fmt.Errorf("failed to unmarshal for deep copy: %w", err)
	}
	return dest, nil
}

// CheckConflicts identifies fields that have conflicting changes between the desired state
// and the latest server state, optionally considering the original state.
//
// A conflict occurs if:
// 1. Original is nil: Desired != Latest (2-way check)
// 2. Original is provided: Desired != Latest AND Desired != Original AND Latest != Original (3-way check)
//
// This allows safe merging when the server has changed a field that the user did not modify.
func CheckConflicts[T any](desired, latest T, original *T, ignoredFields []string) ([]string, error) {
	ignored := make(map[string]bool)
	for _, f := range ignoredFields {
		ignored[f] = true
	}

	valDesired := reflect.ValueOf(desired)
	valLatest := reflect.ValueOf(latest)
	var valOriginal reflect.Value

	if original != nil {
		valOriginal = reflect.ValueOf(*original)
	}

	// Dereference pointers if needed
	if valDesired.Kind() == reflect.Ptr {
		valDesired = valDesired.Elem()
		valLatest = valLatest.Elem()
		if valOriginal.IsValid() && valOriginal.Kind() == reflect.Ptr {
			valOriginal = valOriginal.Elem()
		}
	}

	if valDesired.Kind() != reflect.Struct {
		return nil, fmt.Errorf("CheckConflicts expects struct or pointer to struct, got %s", valDesired.Kind())
	}

	return checkRecursive(valDesired, valLatest, valOriginal, "", ignored)
}

func checkRecursive(valDesired, valLatest, valOriginal reflect.Value, path string, ignored map[string]bool) ([]string, error) {
	var conflicts []string

	// If original is invalid (nil), fallback to 2-way comparison
	hasOriginal := valOriginal.IsValid()

	if !valDesired.IsValid() || !valLatest.IsValid() {
		if valDesired.IsValid() != valLatest.IsValid() {
			// Mismatch between desired and latest
			if hasOriginal {
				// 3-way: Conflict only if Desired != Original AND Latest != Original
				// Note: Validity check is part of equality.
				desiredChanged := valDesired.IsValid() != valOriginal.IsValid()
				latestChanged := valLatest.IsValid() != valOriginal.IsValid()

				if desiredChanged && latestChanged {
					return []string{path}, nil
				}
				return nil, nil
			}
			// 2-way
			return []string{path}, nil
		}
		return nil, nil
	}

	// Optimization: if desired and latest are deep equal, no conflicts
	if reflect.DeepEqual(valDesired.Interface(), valLatest.Interface()) {
		return nil, nil
	}

	// If we have original, check if we can auto-resolve
	if hasOriginal {
		desiredChanged := !reflect.DeepEqual(valDesired.Interface(), valOriginal.Interface())
		latestChanged := !reflect.DeepEqual(valLatest.Interface(), valOriginal.Interface())

		// If user didn't change it, no conflict (we will accept latest in merge)
		if !desiredChanged {
			return nil, nil
		}
		// If server didn't change it, no conflict (we keep desired)
		if !latestChanged {
			return nil, nil
		}
		// Both changed: Real Conflict (proceed to deeper check or return conflict)
	}

	// Handle Pointers and Interfaces
	if valDesired.Kind() == reflect.Ptr || valDesired.Kind() == reflect.Interface {
		// Check nil status first
		if valDesired.IsNil() != valLatest.IsNil() {
			// If one is nil and other is not, they differ.
			// We already did the 3-way DeepEqual check above, so if we are here,
			// and we have original, it means both changed and they are different.
			return []string{path}, nil
		}
		if valDesired.IsNil() {
			return nil, nil
		}

		var elemOriginal reflect.Value
		if hasOriginal && !valOriginal.IsNil() {
			elemOriginal = valOriginal.Elem()
		}

		return checkRecursive(valDesired.Elem(), valLatest.Elem(), elemOriginal, path, ignored)
	}

	switch valDesired.Kind() {
	case reflect.Struct:
		typ := valDesired.Type()
		for i := 0; i < valDesired.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" {
				continue
			}

			// Only check ignored list at the top level (when path is empty)
			if path == "" && ignored[field.Name] {
				continue
			}

			fieldName := field.Name
			newPath := fieldName
			if path != "" {
				newPath = path + "." + fieldName
			}

			var fieldOriginal reflect.Value
			if hasOriginal {
				fieldOriginal = valOriginal.Field(i)
			}

			nested, err := checkRecursive(valDesired.Field(i), valLatest.Field(i), fieldOriginal, newPath, ignored)
			if err != nil {
				return nil, err
			}
			conflicts = append(conflicts, nested...)
		}
	case reflect.Map:
		iter := valDesired.MapRange()
		for iter.Next() {
			key := iter.Key()
			val1 := iter.Value()
			val2 := valLatest.MapIndex(key)

			// Only check for conflicts if the key exists in both maps (desired and latest)
			// If key is missing in latest, it's a deletion or non-existence.
			// Structurally, we iterate desired.

			keyStr := fmt.Sprintf("%v", key)
			if key.Kind() == reflect.String {
				keyStr = key.String()
			}
			newPath := fmt.Sprintf("%s.%s", path, keyStr)

			if !val2.IsValid() {
				// Key in Desired but not in Latest
				if hasOriginal {
					valO := valOriginal.MapIndex(key)
					// If Original had it (User kept it, Server deleted it) -> Conflict?
					// Or (User added it, Server didn't have it) -> No conflict (addition)

					userAdded := !valO.IsValid()
					serverDeleted := valO.IsValid()

					if userAdded {
						// User added, Server didn't have. No conflict.
						continue
					}
					if serverDeleted {
						// User kept it, Server deleted it. Conflict.
						conflicts = append(conflicts, newPath)
						continue
					}
				} else {
					// 2-way: existence mismatch is difference.
					// But typically CheckConflicts focuses on value mismatches for existing keys?
					// Actually, if I want {a:1} and server has {}, that's a conflict?
					// Or just an update?
					// Existing logic: "Only check for conflicts if the key exists in both maps"
					// So we skipped this case before. Let's preserve that for backward compat unless 3-way requires otherwise.
					continue
				}
			}

			var valO reflect.Value
			if hasOriginal {
				valO = valOriginal.MapIndex(key)
			}

			nested, err := checkRecursive(val1, val2, valO, newPath, ignored)
			if err != nil {
				return nil, err
			}
			conflicts = append(conflicts, nested...)
		}
	case reflect.Slice:
		if valDesired.Len() != valLatest.Len() {
			// Length mismatch
			// With 3-way: if User changed length, and Server changed length -> Conflict
			// If User didn't change length, but Server did -> No Conflict (Accept Server)
			// But Slice merging is complex. For now, treat any length mismatch as conflict if both changed.
			// We already passed the top-level DeepEqual check.
			conflicts = append(conflicts, path)
		} else {
			for i := 0; i < valDesired.Len(); i++ {
				idxPath := fmt.Sprintf("%s[%d]", path, i)
				var valO reflect.Value
				if hasOriginal && i < valOriginal.Len() {
					valO = valOriginal.Index(i)
				}
				nested, err := checkRecursive(valDesired.Index(i), valLatest.Index(i), valO, idxPath, ignored)
				if err != nil {
					return nil, err
				}
				conflicts = append(conflicts, nested...)
			}
		}
	default:
		// For basic types, maps, arrays, etc. if we reached here it means DeepEqual failed
		// And we already checked 3-way DeepEqual logic at the start of function.
		// So this is a conflict.
		conflicts = append(conflicts, path)
	}

	return conflicts, nil
}

// MergeChanges creates a new object starting from the desired state and applying
// ignored fields (like Version) from the latest state.
//
// It also performs a 3-way merge if 'original' is provided:
// If Desired == Original (User didn't change) AND Latest != Original (Server changed),
// the Latest value is adopted.
func MergeChanges[T any](desired, latest T, original *T, ignoredFields []string) (T, error) {
	// Start with a copy of desired
	result, err := DeepCopy(desired)
	if err != nil {
		var zero T
		return zero, err
	}

	ignored := make(map[string]bool)
	for _, f := range ignoredFields {
		ignored[f] = true
	}

	valDesired := reflect.ValueOf(desired)
	valLatest := reflect.ValueOf(latest)
	var valOriginal reflect.Value
	if original != nil {
		valOriginal = reflect.ValueOf(*original)
	}

	// Dereference pointers
	if valDesired.Kind() == reflect.Ptr {
		valDesired = valDesired.Elem()
		valLatest = valLatest.Elem()
		if valOriginal.IsValid() && valOriginal.Kind() == reflect.Ptr {
			valOriginal = valOriginal.Elem()
		}
	}

	// Helper to get result value (handling pointer vs struct)
	var valResult reflect.Value
	var finalResult T

	if reflect.TypeOf(desired).Kind() == reflect.Ptr {
		valResult = reflect.ValueOf(result).Elem()
		finalResult = result
	} else {
		ptr := reflect.New(reflect.TypeOf(result))
		ptr.Elem().Set(reflect.ValueOf(result))
		valResult = ptr.Elem()
	}

	// Merge Logic
	// We iterate over fields of the result struct
	typ := valResult.Type()
	for i := 0; i < valResult.NumField(); i++ {
		field := typ.Field(i)
		if field.PkgPath != "" {
			continue
		}

		// 1. Always apply ignored fields from Latest (e.g. Version)
		if ignored[field.Name] {
			valResult.Field(i).Set(valLatest.Field(i))
			continue
		}

		// 2. If 3-way merge is possible
		if valOriginal.IsValid() {
			dVal := valDesired.Field(i)
			lVal := valLatest.Field(i)
			oVal := valOriginal.Field(i)

			// Check if User kept it original
			userUnchanged := reflect.DeepEqual(dVal.Interface(), oVal.Interface())
			// Check if Server changed it
			serverChanged := !reflect.DeepEqual(lVal.Interface(), oVal.Interface())

			if userUnchanged && serverChanged {
				// User didn't care, Server updated it. Adopt Server's value.
				valResult.Field(i).Set(lVal)
			}
		}
	}

	if reflect.TypeOf(desired).Kind() == reflect.Ptr {
		return finalResult, nil
	}

	ptr := reflect.ValueOf(valResult.Addr().Interface())
	return ptr.Elem().Interface().(T), nil
}
