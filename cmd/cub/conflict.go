// Copyright (C) ConfigHub, Inc.
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// deepCopy creates a deep copy of the given object using JSON serialization.
func deepCopy[T any](src T) (T, error) {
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
// and the latest server state.
//
// A conflict occurs if the desired value differs from the latest value in any field
// that is not ignored. This function recursively checks structs and slices to pinpoint
// the exact nested field that differs.
//
// The ignoredFields parameter allows specifying field names to exclude from conflict checking.
// Ignored fields are only checked at the top level.
func CheckConflicts[T any](desired, latest T, ignoredFields []string) ([]string, error) {
	ignored := make(map[string]bool)
	for _, f := range ignoredFields {
		ignored[f] = true
	}

	valDesired := reflect.ValueOf(desired)
	valLatest := reflect.ValueOf(latest)

	// Dereference pointers if needed
	if valDesired.Kind() == reflect.Ptr {
		valDesired = valDesired.Elem()
		valLatest = valLatest.Elem()
	}

	if valDesired.Kind() != reflect.Struct {
		return nil, fmt.Errorf("CheckConflicts expects struct or pointer to struct, got %s", valDesired.Kind())
	}

	return checkRecursive(valDesired, valLatest, "", ignored)
}

func checkRecursive(valDesired, valLatest reflect.Value, path string, ignored map[string]bool) ([]string, error) {
	var conflicts []string

	if !valDesired.IsValid() || !valLatest.IsValid() {
		if valDesired.IsValid() != valLatest.IsValid() {
			return []string{path}, nil
		}
		return nil, nil
	}

	// Optimization: if they are deep equal, no conflicts
	if reflect.DeepEqual(valDesired.Interface(), valLatest.Interface()) {
		return nil, nil
	}

	// Handle Pointers and Interfaces
	if valDesired.Kind() == reflect.Ptr || valDesired.Kind() == reflect.Interface {
		if valDesired.IsNil() != valLatest.IsNil() {
			return []string{path}, nil
		}
		if valDesired.IsNil() {
			return nil, nil
		}
		return checkRecursive(valDesired.Elem(), valLatest.Elem(), path, ignored)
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

			nested, err := checkRecursive(valDesired.Field(i), valLatest.Field(i), newPath, ignored)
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

			// Only check for conflicts if the key exists in both maps
			if !val2.IsValid() {
				continue
			}

			keyStr := fmt.Sprintf("%v", key)
			if key.Kind() == reflect.String {
				keyStr = key.String()
			}
			// Use dot notation for simplicity if key is a string, otherwise bracket
			newPath := fmt.Sprintf("%s.%s", path, keyStr)

			nested, err := checkRecursive(val1, val2, newPath, ignored)
			if err != nil {
				return nil, err
			}
			conflicts = append(conflicts, nested...)
		}
	case reflect.Slice:
		if valDesired.Len() != valLatest.Len() {
			conflicts = append(conflicts, path)
		} else {
			for i := 0; i < valDesired.Len(); i++ {
				idxPath := fmt.Sprintf("%s[%d]", path, i)
				nested, err := checkRecursive(valDesired.Index(i), valLatest.Index(i), idxPath, ignored)
				if err != nil {
					return nil, err
				}
				conflicts = append(conflicts, nested...)
			}
		}
	default:
		// For basic types, maps, arrays, etc. if we reached here it means DeepEqual failed
		conflicts = append(conflicts, path)
	}

	return conflicts, nil
}

// MergeChanges creates a new object starting from the desired state and applying
// ignored fields (like Version) from the latest state.
//
// This assumes that conflict checking has already passed (or we wouldn't be merging),
// so the desired state is what we want to persist, but we need to ensure metadata
// fields match the latest server state to pass version checks.
func MergeChanges[T any](desired, latest T, ignoredFields []string) (T, error) {
	// Start with a copy of desired
	result, err := deepCopy(desired)
	if err != nil {
		var zero T
		return zero, err
	}

	ignored := make(map[string]bool)
	for _, f := range ignoredFields {
		ignored[f] = true
	}

	valLatest := reflect.ValueOf(latest)
	if valLatest.Kind() == reflect.Ptr {
		valLatest = valLatest.Elem()
	}

	// We need to be able to modify result.
	// If T is a pointer, result is a pointer, and we can modify its element.
	// If T is a struct, result is a struct, and we need to address it.
	var valResult reflect.Value
	var finalResult T

	if reflect.TypeOf(desired).Kind() == reflect.Ptr {
		valResult = reflect.ValueOf(result).Elem()
		finalResult = result
	} else {
		ptr := reflect.New(reflect.TypeOf(result))
		ptr.Elem().Set(reflect.ValueOf(result))
		valResult = ptr.Elem()
		// We will need to extract the value from the pointer at the end
		// But we can't do it here easily because of type inference in return.
		// We'll handle the return value construction at the end.
	}

	typ := valResult.Type()
	for i := 0; i < valResult.NumField(); i++ {
		field := typ.Field(i)
		if field.PkgPath != "" {
			continue
		}

		if ignored[field.Name] {
			// Copy from Latest to Result
			valResult.Field(i).Set(valLatest.Field(i))
		}
	}

	if reflect.TypeOf(desired).Kind() == reflect.Ptr {
		return finalResult, nil
	}

	// If we created a pointer for a struct T
	ptr := reflect.ValueOf(valResult.Addr().Interface())
	return ptr.Elem().Interface().(T), nil
}
