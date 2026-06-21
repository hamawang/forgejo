package lfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	git_model "forgejo.org/models/git"
	"forgejo.org/models/perm"
	access_model "forgejo.org/models/perm/access"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unit"
	user_model "forgejo.org/models/user"
	lfs_module "forgejo.org/modules/lfs"
	"forgejo.org/modules/log"
	"forgejo.org/modules/private"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/storage"
)

// See https://github.com/git-lfs/git-lfs/blob/main/docs/proposals/ssh_adapter.md

const (
	batchCommand     = "batch"
	getObjectCommand     = "get-object"
	putObjectCommand     = "put-object"
	lockCommand     = "lock"
	listLockCommand     = "list-lock"
	unlockCommand     = "unlock"
)

type OidLine struct {
	Oid  string
	Size int
	Args map[string]string
}

type SSHAdpater struct {
	bridge        *HTTPBridge
	client        *lfs_module.Client
	ctx           context.Context
	pktAdapter    *PktAdapter
	repository    *repo_model.Repository
	requestedMode perm.AccessMode
	user          *user_model.User
}

func parseArguments(req [][]byte) (map[string]string, error) {
	arguments := make(map[string]string)
	for _, packet := range req {
		if packet == nil {
			break
		}
		key, value, found := strings.Cut(strings.TrimRight(string(packet), "\n"), "=")
		if !found {
			return arguments, fmt.Errorf("Error parsing batch request arguments %q: expected \"key=value\"", packet)
		}
		arguments[key] = value
	}
	return arguments, nil
}

func parseBatchRequest(req [][]byte) ([]lfs_module.Pointer, error) {
	var oidLines []lfs_module.Pointer
	for _, packet := range req {
		if packet == nil {
			break
		}
		values := strings.Split(strings.TrimRight(string(packet), "\n"), " ")
		if len(values) < 2 {
			return oidLines, fmt.Errorf("Error parsing batch request oid %q: expected \"oid size *[key=value]\"", string(packet))
		}
		size, err := strconv.Atoi(values[1])
		if err != nil {
			return oidLines, fmt.Errorf("Error parsing batch request oid's size: %q", values[1])
		}
		oidLines = append(oidLines,
			lfs_module.Pointer{
				Oid:  values[0],
				Size: int64(size),
			})
	}
	return oidLines, nil
}

func (s *SSHAdpater) getCapabilityAdvertisement() []byte {
	return []byte("version=1\n")
}

func (s *SSHAdpater) checkVersionCommand(c []byte) bool {
	return bytes.Equal(c, []byte("version 1\n"))
}

func (s *SSHAdpater) CheckAuthorization() bool {
	perm, err := access_model.GetUserRepoPermission(s.ctx, s.repository, s.user)
	if err != nil {
		log.Error("Unable to GetUserRepoPermission for user %-v in repo %-v Error: %v", s.user, s.repository, err)
		return false
	}

	return perm.CanAccess(s.requestedMode, unit.TypeCode)
}

func (s *SSHAdpater) handleBatchRequest(repository *repo_model.Repository, lfsVerb string) (PktLine, int, error) {
	packets, err := s.pktAdapter.Read()
	if err != nil {
		return nil, http.StatusBadRequest, errors.New("Failed to read batch request data")
	}

	oidLines, err := parseBatchRequest(packets)
	if err != nil {
		return nil, http.StatusBadRequest, fmt.Errorf("Error parsing batch request: %v", err)
	}
	s.bridge.Batch(s.ctx, s.user, repository, lfsVerb, oidLines)

	var batchOidLine PktLine
	for _, oidLine := range oidLines {
		batchLine, err := NewPktLine(fmt.Appendf(nil, "%s %d %s", oidLine.Oid, oidLine.Size, lfsVerb))
		if err != nil {
			return batchOidLine, http.StatusInternalServerError, fmt.Errorf("Error creating batch response: %v", err)
		}
		batchOidLine = append(batchOidLine, batchLine...)
	}
	return batchOidLine, http.StatusOK, nil
}

func (s *SSHAdpater) handlePutObjectRequest(command string, packets [][]byte) (int, error) {
	if s.requestedMode < perm.AccessModeWrite {
		return http.StatusUnauthorized, fmt.Errorf("Requested mode %s does not allow for put-object command", s.requestedMode)
	}
	_, oid, found := strings.Cut(command, " ")
	if !found {
		return http.StatusUnprocessableEntity, fmt.Errorf("Cannot find oid in put-object request: %q", command)
	}
	if len(packets) <= 1 {
		return http.StatusBadRequest, errors.New("Put-object request must have more than 1 packets")
	}
	args, err := parseArguments(packets[1:])
	if err != nil {
		return http.StatusBadRequest, fmt.Errorf("Error parsing put-object arguments: %v", err)
	}
	size, ok := args["size"]
	if !ok {
		return http.StatusBadRequest, fmt.Errorf("Size argument not found in put-object: %q %q", packets, args)
	}

	pointer := &lfs_module.Pointer{Oid: oid}
	if pointer.Size, err = strconv.ParseInt(size, 10, 64); err != nil {
		return http.StatusUnprocessableEntity, fmt.Errorf("Invalid size: %q", size)
	}
	if !pointer.IsValid() {
		return http.StatusUnprocessableEntity, fmt.Errorf("Attempt to access invalid LFS OID[%s] in %s", pointer.Oid, s.repository.Name)
	}

	err = s.bridge.Upload(s.ctx, s.user, s.repository, pointer, s.pktAdapter)
	if err != nil {
		return http.StatusUnprocessableEntity, fmt.Errorf("Error uploading LFS OID[%s]: %v", pointer.Oid, err)
	}
	return http.StatusOK, nil
}

func (s *SSHAdpater) handleVerifyObject(command string, packets [][]byte) (int, error) {
	if s.requestedMode < perm.AccessModeRead {
		return http.StatusUnauthorized, fmt.Errorf("Requested mode %s does not allow for verify-object command", s.requestedMode)
	}
	_, oid, found := strings.Cut(command, " ")
	if !found {
		return http.StatusUnprocessableEntity, fmt.Errorf("Cannot find oid in verify-object request: %q", command)
	}
	if len(packets) <= 1 {
		return http.StatusBadRequest, errors.New("Verify-object request must have more than 1 packets")
	}
	args, err := parseArguments(packets[1:])
	if err != nil {
		return http.StatusBadRequest, fmt.Errorf("Error parsing verify-object arguments: %v", err)
	}
	sizeStr, ok := args["size"]
	if !ok {
		return http.StatusBadRequest, fmt.Errorf("Size argument not found in verify-object: %q %q", packets, args)
	}
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil {
		return http.StatusBadRequest, fmt.Errorf("Size argument (%s) cannot be parsed as an integer in verify-object: %v", sizeStr, err)
	}

	pointer := &lfs_module.Pointer{Oid: oid, Size: size}
	err = s.bridge.Verify(s.ctx, s.user, s.repository, pointer)
	if err != nil {
		return http.StatusBadRequest, fmt.Errorf("verify-object failed: %v", err)
	}

	return http.StatusOK, nil
}

func (s *SSHAdpater) handleGetObjectRequest(command string) (int, error) {
	if s.requestedMode < perm.AccessModeRead {
		return http.StatusUnauthorized, fmt.Errorf("Requested mode %s does not allow for get-object command", s.requestedMode)
	}
	_, oid, found := strings.Cut(command, " ")
	if !found {
		return http.StatusUnprocessableEntity, fmt.Errorf("Cannot find oid in get-object request: %q", command)
	}

	p := lfs_module.Pointer{Oid: oid}
	if !p.IsValid() {
		return http.StatusUnprocessableEntity, errors.New("Oid or size are invalid")
	}
	meta, err := git_model.GetLFSMetaObjectByOid(s.ctx, s.repository.ID, p.Oid)
	if err != nil {
		return http.StatusNotFound, errors.New("Unable to get LFS oid")
	}

	contentStore := lfs_module.NewContentStore()
	content, err := contentStore.Get(meta.Pointer)
	if err != nil {
		return http.StatusNotFound, errors.New("Content not found")
	}
	defer content.Close()
	err = s.pktAdapter.WriteBinaryData(content)
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("Error whilst sending LFS OID[%s] data: %v", p.Oid, err)
	}

	return http.StatusOK, nil
}

func (s *SSHAdpater) handleListLockRequest(packets [][]byte) (PktLine, int, error) {
	requestArgs, err := parseArguments(packets[1:])
	if err != nil {
		return nil, http.StatusBadRequest, fmt.Errorf("Error parsing list-lock arguments: %v", err)
	}

	var lockSpec PktLine
	lockList, err := s.bridge.ListLock(s.ctx, s.user, s.repository, requestArgs)
	if err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("error requesting lock list from bridge: %v", err)
	}

	for _, lock := range lockList.Locks {
		idLine, err := NewPktLine(fmt.Appendf(nil, "lock %s", lock.ID))
		if err != nil {
			return lockSpec, http.StatusInternalServerError, fmt.Errorf("error creating PktLine for lock[%s] id", lock.ID)
		}
		pathLine, err := NewPktLine(fmt.Appendf(nil, "path %s %s", lock.ID, lock.Path))
		if err != nil {
			return lockSpec, http.StatusInternalServerError, fmt.Errorf("error creating PktLine for lock[%s] patch", lock.ID)
		}
		atLine, err := NewPktLine(fmt.Appendf(nil, "locked-at %s %s", lock.ID, lock.LockedAt.Format(time.RFC3339)))
		if err != nil {
			return lockSpec, http.StatusInternalServerError, fmt.Errorf("error creating PktLine for lock[%s] locked-at", lock.ID)
		}
		ownerNameLine, err := NewPktLine(fmt.Appendf(nil, "ownername %s %s", lock.ID, lock.Owner.Name))
		if err != nil {
			return lockSpec, http.StatusInternalServerError, fmt.Errorf("error creating PktLine for lock[%s] ownername", lock.ID)
		}
		var owning string
		if lock.Owner.Name == s.user.Name {
			owning = "ours"
		} else {
			owning = "theirs"
		}
		ownerLine, err := NewPktLine(fmt.Appendf(nil, "owner %s %s", lock.ID, owning))
		if err != nil {
			return lockSpec, http.StatusInternalServerError, fmt.Errorf("error creating PktLine for lock[%s] owner", lock.ID)
		}
		lockSpec = slices.Concat(lockSpec, idLine, pathLine, atLine, ownerNameLine, ownerLine)
	}
	return lockSpec, http.StatusOK, nil
}

func HandleLFSTransfer(ctx context.Context, results *private.ServCommandResults, pktAdapter *PktAdapter,
	requestedMode perm.AccessMode, lfsVerb, tokenString string,
) error {
	if !setting.LFS.StartServer {
		return fmt.Errorf("LFS isn't enabled")
	}
	if err := storage.InitLFS(); err != nil {
		return fmt.Errorf("Cannot initialize LFS storage: %v", err)
	}

	user, err := user_model.GetUserByID(ctx, results.UserID)
	if err != nil {
		return fmt.Errorf("Unable to GetUserById: %v", err)
	}
	repository, err := repo_model.GetRepositoryByOwnerAndName(ctx, results.OwnerName, results.RepoName)
	if err != nil {
		return fmt.Errorf("You must have pull access to %s/%s: %v", results.OwnerName, results.RepoName, err)
	}
	localUrl, err := url.Parse(setting.LocalURL)
	if err != nil {
		return fmt.Errorf("Cannot create local url for LFS HTTP bridge: %v", err)
	}
	client := lfs_module.NewClient(localUrl, nil)
	sshAdapter := SSHAdpater{
		bridge: newHTTPBridge(tokenString), client: &client, ctx: ctx, pktAdapter: pktAdapter, repository: repository,
		requestedMode: requestedMode, user: user,
	}
	if !sshAdapter.CheckAuthorization() {
		return fmt.Errorf("Not authorized to access repository")
	}

	err = pktAdapter.WriteData(sshAdapter.getCapabilityAdvertisement())
	if err != nil {
		return fmt.Errorf("Failed to send capability advertisement: %v", err)
	}
	err = pktAdapter.WriteFlush()
	if err != nil {
		return fmt.Errorf("Failed to flush capability advertisement: %v", err)
	}

	packets, err := pktAdapter.Read()
	if err != nil {
		return fmt.Errorf("Failed to read capability response: %v", err)
	} else if len(packets) != 1 {
		return fmt.Errorf("Unexpected capability response: more than 1 packet received")
	}

	quitExpected := false
	var finalErr error
	if !sshAdapter.checkVersionCommand(packets[0]) {
		err = pktAdapter.WriteHTTPError(http.StatusBadRequest, "Unexpected version received")
		if err != nil {
			return fmt.Errorf("Failed to send version error: %v", err)
		}
		return fmt.Errorf("Failed to match capability: %q", packets[0])
	}
	err = pktAdapter.WriteHTTPOK()
	if err != nil {
		return fmt.Errorf("Failed to send version acknowledgment: %v", err)
	}

	for {
		packets, err = pktAdapter.Read()
		if err != nil {
			if err == io.EOF { // client closed connection
				return nil
			}
			statusErr := pktAdapter.WriteHTTPError(http.StatusInternalServerError, "Failed to read LFS command")
			if statusErr != nil {
				err = errors.Join(err, statusErr)
			}
			return fmt.Errorf("Failed to read LFS command: %v", err)
		} else if len(packets) == 0 {
			statusErr := pktAdapter.WriteHTTPError(http.StatusBadRequest, "Unexpected empty LFS command")
			if statusErr != nil {
				err = errors.Join(err, statusErr)
			}
			return fmt.Errorf("Unexpected empty LFS command: %v", err)
		}

		command := strings.TrimRight(string(packets[0]), "\n")
		if command == "quit" {
			quitErr := pktAdapter.WriteHTTPOK()
			if quitErr != nil {
				if finalErr != nil {
					finalErr = errors.Join(finalErr, quitErr)
				} else {
					finalErr = quitErr
				}
			}
			break
		} else if quitExpected {
			return fmt.Errorf("Unexpected LFS command waiting for quit: %q", packets)
		}

		if command == "batch" {
			batchOidLine, status, err := sshAdapter.handleBatchRequest(repository, lfsVerb)
			if err != nil {
				statusErr := pktAdapter.WriteHTTPError(status, err.Error())
				if statusErr != nil {
					return fmt.Errorf("Failed reporting error during batch handling: %v", errors.Join(err, statusErr))
				}
				finalErr = err
				quitExpected = true
				continue
			}
			statusPkt, err := NewPktLine(fmt.Appendf(nil, "status %d\n", 200))
			if err != nil {
				return fmt.Errorf("Error creating status PktLine: %v", err)
			}
			if err := pktAdapter.WriteSplitPacket(statusPkt, batchOidLine); err != nil {
				return fmt.Errorf("Error sending batch response: %v", err)
			}
		} else if command == "list-lock" {
			lockSpec, status, err := sshAdapter.handleListLockRequest(packets)
			if err != nil {
				statusErr := pktAdapter.WriteHTTPError(status, err.Error())
				if statusErr != nil {
					return fmt.Errorf("Failed reporting error during list-lock handling: %v", errors.Join(err, statusErr))
				}
				finalErr = err
				quitExpected = true
				continue
			}
			statusPkt, err := NewPktLine(fmt.Appendf(nil, "status %d\n", 200))
			if err != nil {
				return fmt.Errorf("Error creating status PktLine: %v", err)
			}
			if err := pktAdapter.WriteSplitPacket(statusPkt, lockSpec); err != nil {
				return fmt.Errorf("Error sending list-lock response: %v", err)
			}
		} else if strings.HasPrefix(command, "put-object") {
			status, err := sshAdapter.handlePutObjectRequest(command, packets)
			if err != nil {
				statusErr := pktAdapter.WriteHTTPError(status, err.Error())
				if statusErr != nil {
					return fmt.Errorf("Failed error reporting for put-object request handling: %v", errors.Join(err, statusErr))
				}
				finalErr = err
				quitExpected = true
				continue
			}
			if err := pktAdapter.WriteHTTPOK(); err != nil {
				return fmt.Errorf("Error sending OK response to put-object: %v", err)
			}
		} else if strings.HasPrefix(command, "verify-object") {
			status, err := sshAdapter.handleVerifyObject(command, packets)
			if err != nil {
				statusErr := pktAdapter.WriteHTTPError(status, err.Error())
				if statusErr != nil {
					return fmt.Errorf("Failed error reporting for put-object request handling: %v", errors.Join(err, statusErr))
				}
				finalErr = err
				quitExpected = true
				continue
			}
			if err := pktAdapter.WriteHTTPOK(); err != nil {
				return fmt.Errorf("Error sending OK response to put-object: %v", err)
			}
		} else if strings.HasPrefix(command, "get-object") {
			statusCode, err := sshAdapter.handleGetObjectRequest(command)
			if err != nil {
				err := pktAdapter.WriteHTTPError(statusCode, err.Error())
				if err != nil {
					return fmt.Errorf("Error sending error status: %v", err)
				}
				quitExpected = true
				continue
			}
		} else {
			if err := pktAdapter.WriteHTTPError(http.StatusBadRequest, fmt.Sprintf("Unrecognized command: %q", command)); err != nil {
				return fmt.Errorf("Unrecognized LFS command: %v", err)
			}
			quitExpected = true
		}
	}
	if finalErr != nil {
		return fmt.Errorf("Unexpected error during LFS transfer: %v", err)
	}
	return nil
}
