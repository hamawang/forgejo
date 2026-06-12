// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPLv3-or-later

package forgery

import (
	"testing"

	"forgejo.org/models/perm"
	repo_model "forgejo.org/models/repo"
	user_model "forgejo.org/models/user"
	repo_module "forgejo.org/modules/repository"

	"github.com/stretchr/testify/require"
)

func AddCollaborator(t testing.TB, repo *repo_model.Repository, user *user_model.User, mode perm.AccessMode) {
	t.Helper()

	require.NoError(t, repo_module.AddCollaborator(t.Context(), repo, user))
	require.NoError(t, repo_model.ChangeCollaborationAccessMode(t.Context(), repo, user.ID, mode))
}
