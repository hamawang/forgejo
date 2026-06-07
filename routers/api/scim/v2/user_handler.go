package v2

import (
	"net/http"
	"strconv"

	"forgejo.org/models/auth"
	"forgejo.org/models/db"
	"forgejo.org/models/user"
	"forgejo.org/modules/log"
	forgejo_optional "forgejo.org/modules/optional"
	user_service "forgejo.org/services/user"

	"github.com/elimity-com/scim"
	"github.com/elimity-com/scim/errors"
	"github.com/elimity-com/scim/optional"
	"github.com/elimity-com/scim/schema"
)

type userResourceHandler struct {
	sourceID int64
}

// resolveUser parses the SCIM resource ID and looks up the Forgejo user,
// verifying it belongs to the given SCIM source.
func resolveUser(r *http.Request, id string, sourceID int64) (*user.User, error) {
	userID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || userID == 0 {
		return nil, errors.ScimErrorResourceNotFound(id)
	}
	u, err := user.GetUserByID(r.Context(), userID)
	if err != nil {
		if user.IsErrUserNotExist(err) {
			return nil, errors.ScimErrorResourceNotFound(id)
		}
		return nil, err
	}
	// Exclude orgs, remote users and bots
	if u.Type != user.UserTypeIndividual || u.LoginSource != sourceID {
		return nil, errors.ScimErrorResourceNotFound(id)
	}
	return u, nil
}

// toResource converts a Forgejo user to a SCIM Resource.
func toResource(u *user.User) scim.Resource {
	attrs := scim.ResourceAttributes{
		"userName": u.Name,
		"emails": []map[string]any{
			{"value": u.Email, "primary": true},
		},
		"active": u.IsActive,
	}
	if u.FullName != "" {
		attrs["displayName"] = u.FullName
	}
	res := scim.Resource{
		ID:         strconv.FormatInt(u.ID, 10),
		Attributes: attrs,
	}
	if u.LoginSource != 0 {
		res.ExternalID = optional.NewString(u.LoginName)
	}
	return res
}

// extractPrimaryEmail returns the primary email from the SCIM emails array.
func extractPrimaryEmail(attrs scim.ResourceAttributes) string {
	raw, ok := attrs["emails"]
	if !ok {
		return ""
	}
	arr, ok := raw.([]any)
	if !ok {
		return ""
	}
	for _, entry := range arr {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if primary, _ := m["primary"].(bool); primary {
			if val, ok := m["value"].(string); ok {
				return val
			}
		}
	}
	if len(arr) > 0 {
		if m, ok := arr[0].(map[string]any); ok {
			if val, ok := m["value"].(string); ok {
				return val
			}
		}
	}
	return ""
}

func (h userResourceHandler) Create(r *http.Request, attributes scim.ResourceAttributes) (scim.Resource, error) {
	u := &user.User{}

	if userName, _ := attributes["userName"].(string); userName != "" {
		u.Name = userName
	} else {
		return scim.Resource{}, errors.ScimErrorBadRequest("attr `userName` missing")
	}

	if displayName, _ := attributes["displayName"].(string); displayName != "" {
		u.FullName = displayName
	}

	if email := extractPrimaryEmail(attributes); email != "" {
		u.Email = email
	} else {
		return scim.Resource{}, errors.ScimErrorBadRequest("primary email missing")
	}

	externalID, _ := attributes[schema.CommonAttributeExternalID].(string)
	if externalID == "" {
		return scim.Resource{}, errors.ScimErrorBadRequest(schema.CommonAttributeExternalID + " is required to link the SCIM user to an OAuth2 login")
	}
	u.LoginType = auth.OAuth2
	u.LoginSource = h.sourceID
	u.LoginName = externalID

	active := true
	if v, ok := attributes["active"].(bool); ok {
		active = v
	}
	u.IsActive = active
	u.ProhibitLogin = !active

	if err := user.CreateUser(r.Context(), u); err != nil {
		if user.IsErrUserAlreadyExist(err) {
			return scim.Resource{}, errors.ScimErrorUniqueness
		}
		log.Error("SCIM: failed to create user: %v", err)
		return scim.Resource{}, errors.ScimErrorInternal
	}

	return toResource(u), nil
}

func (h userResourceHandler) Get(r *http.Request, id string) (scim.Resource, error) {
	u, err := resolveUser(r, id, h.sourceID)
	if err != nil {
		return scim.Resource{}, err
	}
	return toResource(u), nil
}

func (h userResourceHandler) GetAll(r *http.Request, params scim.ListRequestParams) (scim.Page, error) {
	ctx := r.Context()

	opts := &user.SearchUserOptions{
		SourceID: forgejo_optional.Some[int64](h.sourceID),
	}

	// count=0 means "return totalResults only, no resources" (RFC 7644 §3.4.2.4).
	if params.Count == 0 {
		opts.ListOptions = db.ListOptions{PageSize: 1, Page: 1}
	} else {
		page := (params.StartIndex-1)/params.Count + 1
		opts.ListOptions = db.ListOptions{PageSize: params.Count, Page: page}
	}

	users, total, err := user.SearchUsers(ctx, opts)
	if err != nil {
		log.Error("SCIM: failed to list users: %v", err)
		return scim.Page{}, errors.ScimErrorInternal
	}

	// count=0 means "return totalResults only, no resources" (RFC 7644 §3.4.2.4).
	if params.Count == 0 {
		return scim.Page{
			Resources:    []scim.Resource{},
			TotalResults: int(total),
		}, nil
	}

	resources := make([]scim.Resource, len(users))
	for i, u := range users {
		resources[i] = toResource(u)
	}

	return scim.Page{
		Resources:    resources,
		TotalResults: int(total),
	}, nil
}

func (h userResourceHandler) Replace(r *http.Request, id string, attributes scim.ResourceAttributes) (scim.Resource, error) {
	ctx := r.Context()

	u, err := resolveUser(r, id, h.sourceID)
	if err != nil {
		return scim.Resource{}, err
	}

	if userName, _ := attributes["userName"].(string); userName != "" {
		if userName != u.Name {
			if err := user_service.AdminRenameUser(ctx, u, userName); err != nil {
				log.Error("SCIM: failed to rename user: %v", err)
				return scim.Resource{}, errors.ScimErrorInternal
			}
		}
	} else {
		return scim.Resource{}, errors.ScimErrorBadRequest("attr `userName` missing")
	}

	displayName, _ := attributes["displayName"].(string)
	if u.FullName != displayName {
		u.FullName = displayName
		if err = user.UpdateUserCols(ctx, u, "full_name"); err != nil {
			log.Error("SCIM: failed to update user full name: %v", err)
			return scim.Resource{}, errors.ScimErrorInternal
		}
	}

	if email := extractPrimaryEmail(attributes); email != "" {
		if u.Email != email {
			if err := user_service.AdminAddOrSetPrimaryEmailAddress(ctx, u, email); err != nil {
				log.Error("SCIM: failed to update user email: %v", err)
				return scim.Resource{}, errors.ScimErrorInternal
			}
		}
	} else {
		return scim.Resource{}, errors.ScimErrorBadRequest("primary email missing")
	}

	if active, ok := attributes["active"].(bool); ok {
		if u.IsActive != active || u.ProhibitLogin == active {
			u.IsActive = active
			u.ProhibitLogin = !active

			if err = user.UpdateUserCols(ctx, u, "is_active", "prohibit_login"); err != nil {
				log.Error("SCIM: failed to update user active status: %v", err)
				return scim.Resource{}, errors.ScimErrorInternal
			}
		}
	}

	return toResource(u), nil
}

func (h userResourceHandler) Delete(r *http.Request, id string) error {
	u, err := resolveUser(r, id, h.sourceID)
	if err != nil {
		return err
	}
	return user_service.DeleteUser(r.Context(), u, true)
}

func (h userResourceHandler) Patch(_ *http.Request, _ string, _ []scim.PatchOperation) (scim.Resource, error) {
	return scim.Resource{}, errors.ScimErrorBadRequest("SCIM PATCH is not implemented.")
}
