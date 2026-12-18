// Copyright © 2026 Harness Inc.
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	covclient "github.com/harness/cli/v3/modules/ci/coverage/client"
	"github.com/harness/cli/v3/modules/ci/coverage/format"
)

// newSignURLRequest maps one upload's flags and encoded report to the
// presign request body.
func newSignURLRequest(params *uploadParams, mergeBaseSHA string, enc format.EncodeResult) covclient.SignURLRequest {
	return covclient.SignURLRequest{
		TargetScope:   uploadTargetScope(params),
		Provider:      params.provider,
		BaseURL:       params.baseURL,
		Owner:         params.owner,
		Identifier:    params.identifier,
		CommitID:      params.commitID,
		DefaultBranch: params.defaultBranch,
		Branch:        params.branch,
		BaseBranch:    params.base,
		BuildID:       params.buildID,
		PipelineID:    params.pipelineID,
		ExecutionID:   params.executionID,
		PullRequestID: params.pullReqID,
		MergeBaseSHA:  mergeBaseSHA,
		Tags:          params.tags,
		Version:       1,
		Format:        enc.Format,
		SkippedKeys:   enc.SkippedKeys,
		DiffByFile:    enc.DiffByFile,
	}
}

// putReportBytes uploads the encoded report directly to the
// presigned storage location. This is deliberately a bare HTTP call, not
// client.Client: the presigned URL is not a Harness host and must carry no
// Harness auth header — authorization is already embedded in the URL.
func putReportBytes(ctx context.Context, location string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, location, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("building storage upload request: %w", stripRequestURL(err))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("uploading coverage report: %w", stripRequestURL(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("storage upload returned status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// stripRequestURL removes a *url.Error's URL from err. The presigned storage
// URL is a bearer credential and net/http embeds it in transport errors.
func stripRequestURL(err error) error {
	var urlErr *url.Error
	if err == nil || !errors.As(err, &urlErr) || urlErr.URL == "" {
		return err
	}
	inner := urlErr.Err
	if inner == nil {
		inner = errors.New(urlErr.Op)
	}
	redacted := strings.ReplaceAll(err.Error(), urlErr.Error(), inner.Error())
	redacted = strings.ReplaceAll(redacted, urlErr.URL, "")
	return errors.New(redacted)
}
