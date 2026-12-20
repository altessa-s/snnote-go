//go:build snnote_test

// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snnote

// CConstants lets the external tests hold the Go constants against the C
// library's.
var CConstants = cConstants

// LogInstalls answers how many times the C log sink was installed.
func LogInstalls() int32 { return logInstallCount() }

// CLookupMatches compares lookups over Go values with the C library.
var CLookupMatches = cLookupMatches

// RequiredStringNulls lists the required C strings that are NULL after parsing data.
var RequiredStringNulls = requiredStringNulls

// ConversionBoundaryChecks runs the checks that feed C views the parser never emits to the Go converter.
var ConversionBoundaryChecks = conversionBoundaryChecks

// CountDownwardAreas counts the disabled areas of data when the native host rounds floating-point values downward.
var CountDownwardAreas = countDownwardAreas
