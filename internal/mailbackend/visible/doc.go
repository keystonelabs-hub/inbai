// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

// Package visible turns the body of a received message into the text a person
// would see in a mail app.
//
// HTML returns the visible text of an HTML part and drops text hidden by styling.
// Clean removes invisible characters. Preview shortens text for a list.
//
// It is best effort. It reads the common ways to hide text and does not render
// CSS the way a mail app does. Mail stays untrusted whatever this package returns.
// The package does no I/O and knows nothing about a mail backend.
package visible
