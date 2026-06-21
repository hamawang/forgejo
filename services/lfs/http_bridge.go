package lfs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	repo_model "forgejo.org/models/repo"
	user_model "forgejo.org/models/user"
	lfs_module "forgejo.org/modules/lfs"
	"forgejo.org/modules/proxy"
	"forgejo.org/modules/setting"
	api "forgejo.org/modules/structs"
)

type HTTPBridge struct {
	client    *http.Client
	bearer     string
}

func newHTTPBridge(token string) *HTTPBridge {
	httpTransport := &http.Transport{
		Proxy: proxy.Proxy(),
		MaxConnsPerHost: 1,
		MaxIdleConns: 1,
		IdleConnTimeout: time.Second,
		WriteBufferSize: MaxPacketLength,
	}

	hc := &http.Client{Transport: httpTransport}
	client := &HTTPBridge{
		client:   hc,
		bearer: fmt.Sprintf("Bearer %s", token),
	}

	return client
}

func (b *HTTPBridge) createRequest(ctx context.Context, method, url, username, reponame string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, fmt.Errorf("error creating bridge request: %v", err)
	}
	req.Header.Set("Accept", lfs_module.AcceptHeader)
	req.Header.Set("Content-Type", lfs_module.AcceptHeader)
	req.Header.Set("User-Agent", lfs_module.UserAgentHeader)
	req.Header.Set("username", username)
	req.Header.Set("reponame", reponame)
	req.Header.Set("Authorization", b.bearer)
	return req, nil
}

func (b *HTTPBridge) performRequest(ctx context.Context, request *http.Request) (*http.Response, error) {
	resp, err := b.client.Do(request)
	if err != nil {
		select {
		case <-ctx.Done():
			return resp, ctx.Err()
		default:
		}
		return resp, err
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("bridge failed with %d status and body cannot by read: %v", resp.StatusCode, err)
		}
		return nil, fmt.Errorf("bridge failed with %d status: %s", resp.StatusCode, body)
	}

	return resp, nil
}

func (b *HTTPBridge) Batch(
	ctx context.Context, user *user_model.User, repository *repo_model.Repository, operation string, objects []lfs_module.Pointer,
) (*lfs_module.BatchResponse, error) {
	url := fmt.Sprintf("%s%s.git/info/lfs/objects/batch", setting.LocalURL, repository.FullName())

	request := &lfs_module.BatchRequest{Operation: operation, Transfers: nil, Ref: nil, Objects: objects}
	body := new(bytes.Buffer)
	err := json.NewEncoder(body).Encode(request)
	if err != nil {
		return nil, fmt.Errorf("Error encoding batch request: %v", err)
	}

	req, err := b.createRequest(ctx, http.MethodPost, url, user.Name, repository.Name, body)
	if err != nil {
		return nil, err
	}
	resp, err := b.performRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var response lfs_module.BatchResponse
	err = json.NewDecoder(resp.Body).Decode(&response)
	if err != nil {
		return nil, fmt.Errorf("Error decoding json: %v", err)
	}
	return &response, nil
}

func (b *HTTPBridge) ListLock(ctx context.Context, user *user_model.User, repository *repo_model.Repository, args map[string]string,
) (*api.LFSLockList, error) {
	var reqURL strings.Builder
	fmt.Fprintf(&reqURL, "%s%s.git/info/lfs/locks", setting.LocalURL, repository.FullName())
	for _, argName := range []string{"path", "id", "cursor", "refspec"} {
		argValue, ok := args[argName]
		if ok {
			fmt.Fprintf(&reqURL, "&%s=%s", argName, argValue)
		}
	}
	limitStr, ok := args["limit"]
	if ok {
		limit, err := strconv.Atoi(limitStr)
		if err != nil {
			fmt.Fprintf(&reqURL, "&limit=%d", limit)
		}
	}

	req, err := b.createRequest(ctx, http.MethodGet, reqURL.String(), user.Name, repository.Name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.performRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var response api.LFSLockList
	err = json.NewDecoder(resp.Body).Decode(&response)
	if err != nil {
		return nil, fmt.Errorf("Error decoding json: %v", err)
	}
	return &response, nil
}

func (b *HTTPBridge) Upload(ctx context.Context, user *user_model.User, repository *repo_model.Repository,
	pointer *lfs_module.Pointer, pktAdapter *PktAdapter,
) error {
	url := fmt.Sprintf("%s%s.git/info/lfs/objects/%s/%d", setting.LocalURL, repository.FullName(), pointer.Oid, pointer.Size)

	binaryReader := pktAdapter.GetBinaryReader(int(pointer.Size))
	defer func() {
		io.Copy(io.Discard, binaryReader) // Make sure to consume all data
	}()

	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := b.createRequest(requestCtx, http.MethodPut, url, user.Name, repository.Name, binaryReader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Transfer-Encoding", "chunked")
	req.ContentLength = pointer.Size
	resp, err := b.performRequest(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if !binaryReader.IsDone() { // Needed if server didn't read all the request data
		cancel()
		binaryReader.Close()
	}
	return nil
}

func (b *HTTPBridge) Verify(ctx context.Context, user *user_model.User, repository *repo_model.Repository,
	pointer *lfs_module.Pointer,
) error {
	url := fmt.Sprintf("%s%s.git/info/lfs/verify", setting.LocalURL, repository.FullName())

	body, err := json.Marshal(pointer)
	if err != nil {
		return fmt.Errorf("Error encoding verify request: %v", err)
	}

	req, err := b.createRequest(ctx, http.MethodPost, url, user.Name, repository.Name, bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := b.performRequest(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return nil
}
