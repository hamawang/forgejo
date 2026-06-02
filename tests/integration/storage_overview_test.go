// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"net/http"
	"testing"

	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/test"
	"forgejo.org/routers"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
)

// TestStorageOverviewQuotaDisabled verifies that the storage overview pages
// return 404 when quota is disabled, for both user and organization scopes.
func TestStorageOverviewQuotaDisabled(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	defer test.MockVariableValue(&setting.Quota.Enabled, false)()
	defer test.MockVariableValue(&testWebRoutes, routers.NormalRoutes())()

	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{Name: "user2"})
	session := loginUser(t, user.Name)

	session.MakeRequest(t, NewRequest(t, "GET", "/user/settings/storage_overview"), http.StatusNotFound)
	session.MakeRequest(t, NewRequest(t, "GET", "/org/org3/settings/storage_overview"), http.StatusNotFound)
}

// TestStorageOverviewUserRepoList verifies the end-to-end rendering of the user
// storage overview: the page must wire the repository table and show the user's
// actual repositories with their size columns.
func TestStorageOverviewUserRepoList(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()
	defer test.MockVariableValue(&testWebRoutes, routers.NormalRoutes())()

	session := loginUser(t, "user2")

	req := NewRequest(t, "GET", "/user/settings/storage_overview")
	resp := session.MakeRequest(t, req, http.StatusOK)
	htmlDoc := NewHTMLParser(t, resp.Body)

	// The table headers (name / git size / lfs size) must be present.
	assert.Equal(t, 3, htmlDoc.doc.Find("table thead tr th").Length())

	// A known repository owned by user2 must be linked in the table body, and
	// its row must carry the three size/name columns.
	row := htmlDoc.doc.Find("table tbody tr td a[href='/user2/repo1']").Closest("tr")
	assert.Equal(t, 1, row.Length(), "repo1 must be listed for its owner")
	assert.Equal(t, 3, row.Find("td").Length())
}

// TestStorageOverviewOrgRepoList verifies the org storage overview renders the
// repository table with the organization's repositories.
func TestStorageOverviewOrgRepoList(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()
	defer test.MockVariableValue(&testWebRoutes, routers.NormalRoutes())()

	// user2 is an owner of org3.
	session := loginUser(t, "user2")

	req := NewRequest(t, "GET", "/org/org3/settings/storage_overview")
	resp := session.MakeRequest(t, req, http.StatusOK)
	htmlDoc := NewHTMLParser(t, resp.Body)

	assert.Equal(t, 3, htmlDoc.doc.Find("table thead tr th").Length())
	assert.Positive(t, htmlDoc.doc.Find("table tbody tr td a").Length(), "org3 repositories must be listed")
}

// TestStorageOverviewEmptyState verifies that a user with no repositories sees
// the empty-state message instead of a list of rows.
func TestStorageOverviewEmptyState(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()
	defer test.MockVariableValue(&testWebRoutes, routers.NormalRoutes())()

	// user1 owns no repositories.
	session := loginUser(t, "user1")

	req := NewRequest(t, "GET", "/user/settings/storage_overview")
	resp := session.MakeRequest(t, req, http.StatusOK)

	assert.Contains(t, resp.Body.String(), "You do not own any repositories.")
}
