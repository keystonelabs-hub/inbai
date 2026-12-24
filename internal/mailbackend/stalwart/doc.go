// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

// Package stalwart calls Stalwart over JMAP.
// It must not import or vendor Stalwart source.
// Bootstrap is the first-boot call. Mail is the mailbackend.Backend.
//
// A message is returned as a person sees it in a mail app, as far as package
// visible can tell: its subject, text, preview and attachment names leave out
// text that the message hides, characters that draw nothing, and a part that
// not every mail app shows. See GetMessage and visibleBody.
package stalwart
