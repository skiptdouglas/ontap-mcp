package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// GenericGetOptions controls pagination and response-size safeguards for GenericGetWithOptions.
type GenericGetOptions struct {
	// MaxRecords caps the total number of records returned across pages.
	// Zero means unlimited.
	MaxRecords int

	// MaxResponseBytes caps the approximate serialized JSON size of the response.
	// Zero means unlimited.
	MaxResponseBytes int
}

// Truncation reasons returned in GenericGetResult.TruncatedReason.
const (
	TruncatedReasonMaxRecords       = "max_records"
	TruncatedReasonMaxResponseBytes = "max_response_bytes"
)

// GenericGetResult is the outcome of a GenericGetWithOptions call.
type GenericGetResult struct {
	Raw             json.RawMessage
	Truncated       bool
	TruncatedReason string
	Next            string
}

type genericGetPayload struct {
	Records    []json.RawMessage `json:"records"`
	NumRecords int               `json:"num_records"`
	Truncated  bool              `json:"truncated,omitempty"`
	Next       string            `json:"next,omitempty"`
}

// genericGetEnvelopeOverhead is a conservative byte allowance for the surrounding
// JSON envelope ({"records":[],"num_records":...,"truncated":true,"next":"..."}).
const genericGetEnvelopeOverhead = 128

// GenericGetWithOptions executes a GET request against an ONTAP REST endpoint with
// optional record-count and response-size caps, reporting truncation and next-page metadata.
func (c *Client) GenericGetWithOptions(ctx context.Context, path string, params url.Values, opts GenericGetOptions) (GenericGetResult, error) {
	clonedParams := url.Values{}
	for k, vals := range params {
		clonedParams[k] = append([]string(nil), vals...)
	}

	countOnly := strings.EqualFold(clonedParams.Get("return_records"), "false")
	if !countOnly && clonedParams.Get("max_records") == "" {
		pageSize := defaultPageSize
		if opts.MaxRecords > 0 && opts.MaxRecords < pageSize {
			pageSize = opts.MaxRecords
		}
		clonedParams.Set("max_records", strconv.Itoa(pageSize))
	}

	nextURL := "/api" + path
	if len(clonedParams) > 0 {
		nextURL += "?" + clonedParams.Encode()
	}

	var (
		allRecords      []json.RawMessage
		accumulatedSize int
		prevURL         string
		prevPageNext    string
		truncated       bool
		truncatedReason string
		nextLink        string
	)

	for {
		var buf bytes.Buffer
		builder := c.baseRequestBuilder(nextURL, nil, nil).
			ToBytesBuffer(&buf)
		if err := c.buildAndExecuteRequest(ctx, builder); err != nil {
			return GenericGetResult{}, err
		}

		var page paginatedResponse
		if err := json.Unmarshal(buf.Bytes(), &page); err != nil {
			return GenericGetResult{}, fmt.Errorf("failed to decode ONTAP response from %s: %w", nextURL, err)
		}
		if page.Records == nil {
			raw := buf.Bytes()
			if opts.MaxResponseBytes > 0 && len(raw) > opts.MaxResponseBytes {
				return GenericGetResult{}, fmt.Errorf(
					"response size (%d bytes) exceeds maximum allowed (%d bytes); narrow the request using the 'fields' parameter",
					len(raw), opts.MaxResponseBytes,
				)
			}
			return GenericGetResult{Raw: raw}, nil
		}

		pageNext := ""
		if page.Links != nil && page.Links.Next != nil {
			pageNext = page.Links.Next.Href
		}

		stoppedMidPage := false
		for i, rec := range page.Records {
			if opts.MaxRecords > 0 && len(allRecords) >= opts.MaxRecords {
				truncated = true
				truncatedReason = TruncatedReasonMaxRecords
				stoppedMidPage = true
				break
			}

			if opts.MaxResponseBytes > 0 {
				nextSize := genericGetEnvelopeOverhead + accumulatedSize + len(rec)
				if len(allRecords) > 0 {
					nextSize++ // comma separator
				}
				if nextSize > opts.MaxResponseBytes {
					if len(allRecords) == 0 {
						return GenericGetResult{}, fmt.Errorf(
							"single record (%d bytes) exceeds response size limit (%d bytes); narrow the request using the 'fields' parameter",
							len(rec), opts.MaxResponseBytes,
						)
					}
					truncated = true
					truncatedReason = TruncatedReasonMaxResponseBytes
					stoppedMidPage = true
					if i == 0 && prevPageNext != "" {
						// We finished the previous page cleanly before hitting the byte cap on page N+1.
						nextLink = prevPageNext
					}
					break
				}
			}

			if len(allRecords) > 0 {
				accumulatedSize++
			}
			accumulatedSize += len(rec)
			allRecords = append(allRecords, rec)
		}

		if stoppedMidPage {
			break
		}

		if opts.MaxRecords > 0 && len(allRecords) >= opts.MaxRecords {
			if pageNext != "" {
				truncated = true
				truncatedReason = TruncatedReasonMaxRecords
				nextLink = pageNext
			}
			break
		}

		if pageNext == "" {
			break
		}

		prevPageNext = pageNext
		nextURL = pageNext
		if !strings.HasPrefix(nextURL, "/api") {
			nextURL = "/api" + nextURL
		}
		if nextURL == prevURL {
			break
		}
		prevURL = nextURL
	}

	if allRecords == nil {
		allRecords = []json.RawMessage{}
	}

	payload := genericGetPayload{
		Records:    allRecords,
		NumRecords: len(allRecords),
		Truncated:  truncated,
		Next:       nextLink,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return GenericGetResult{}, err
	}
	return GenericGetResult{
		Raw:             raw,
		Truncated:       truncated,
		TruncatedReason: truncatedReason,
		Next:            nextLink,
	}, nil
}
