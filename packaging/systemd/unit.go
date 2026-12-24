// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

// Package systemd holds the systemd units that run inbaid. The unit files in
// this directory are the only copy; inbai service install writes these bytes.
package systemd

import _ "embed"

// Unit is packaging/systemd/inbaid.service.
//
//go:embed inbaid.service
var Unit []byte

// Socket is packaging/systemd/inbaid.socket.
//
//go:embed inbaid.socket
var Socket []byte
