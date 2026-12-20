// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package stalwart

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func (c *Client) upload(ctx context.Context, accountID, contentType string, data []byte) (string, error) {
	if c == nil {
		return "", fmt.Errorf("missing stalwart client")
	}
	if accountID == "" {
		return "", fmt.Errorf("upload needs an account")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	endpoint := strings.TrimRight(c.BaseURL, "/") + "/jmap/upload/" + url.PathEscape(accountID)
	// data is a byte slice, so a busy answer can be sent again in full.
	status, body, err := c.post(ctx, "upload", endpoint, contentType, data, 1<<20)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return "", fmt.Errorf("stalwart upload returned HTTP %d", status)
	}
	var got struct {
		BlobID string `json:"blobId"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		return "", err
	}
	if got.BlobID == "" {
		return "", fmt.Errorf("stalwart upload returned no blob id")
	}
	return got.BlobID, nil
}
