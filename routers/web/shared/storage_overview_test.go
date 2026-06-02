// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package shared

import (
	"sort"
	"testing"

	repo_model "forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/test"
	"forgejo.org/services/context"
	"forgejo.org/services/contexttest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testTpl = "user/settings/storage_overview"

// user2 owns several repositories in the fixtures; user1 owns none.
const (
	ownerWithRepos    = int64(2)
	ownerWithoutRepos = int64(1)
)

// runOverview executes the handler for the given query string on behalf of the
// owner themselves (Doer == owner) and returns the resulting context so the
// caller can assert on ctx.Data.
func runOverview(t *testing.T, query string, ownerID int64) *context.Context {
	t.Helper()
	ctx, _ := contexttest.MockContext(t, "/user/settings/storage_overview"+query)
	ctx.Doer = unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: ownerID})
	StorageOverview(ctx, ownerID, testTpl)
	return ctx
}

func repoNames(repos repo_model.RepositoryList) []string {
	names := make([]string, len(repos))
	for i, r := range repos {
		names[i] = r.LowerName
	}
	return names
}

// The default sort is "reversegitsize", and any unknown value must fall back to
// it rather than being passed through to the query layer.
func TestStorageOverviewSortType(t *testing.T) {
	unittest.PrepareTestEnv(t)
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()

	cases := []struct{ query, expected string }{
		{"", "reversegitsize"},
		{"?sort=not_a_valid_sort", "reversegitsize"},
		{"?sort=alphabetically", "alphabetically"},
		{"?sort=lfssize", "lfssize"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			ctx := runOverview(t, tc.query, ownerWithRepos)
			assert.Equal(t, tc.expected, ctx.Data["SortType"])
		})
	}
}

// Sorting must actually order the returned repositories, not merely echo the
// requested sort key back into ctx.Data. Sizes are all 0 in the fixtures, so
// alphabetical ordering is the deterministic case we can assert on.
func TestStorageOverviewSortOrdersResults(t *testing.T) {
	unittest.PrepareTestEnv(t)
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()

	asc := repoNames(runOverview(t, "?sort=alphabetically", ownerWithRepos).Data["Repos"].(repo_model.RepositoryList))
	desc := repoNames(runOverview(t, "?sort=reversealphabetically", ownerWithRepos).Data["Repos"].(repo_model.RepositoryList))

	require.NotEmpty(t, asc)
	assert.True(t, sort.SliceIsSorted(asc, func(i, j int) bool { return asc[i] < asc[j] }),
		"ascending sort must order repositories by name: %v", asc)
	assert.True(t, sort.SliceIsSorted(desc, func(i, j int) bool { return desc[i] > desc[j] }),
		"descending sort must reverse the order: %v", desc)
	assert.NotEqual(t, asc, desc, "the two sort directions must differ")
}

// Only repositories owned by the requested user must be listed.
func TestStorageOverviewOnlyOwnerRepos(t *testing.T) {
	unittest.PrepareTestEnv(t)
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()

	repos := runOverview(t, "", ownerWithRepos).Data["Repos"].(repo_model.RepositoryList)
	require.NotEmpty(t, repos)
	for _, r := range repos {
		assert.Equal(t, ownerWithRepos, r.OwnerID)
	}
}

// Total must reflect the full repository count across all pages, not just the
// number of rows on the current page.
func TestStorageOverviewTotalSpansAllPages(t *testing.T) {
	unittest.PrepareTestEnv(t)
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()
	defer test.MockVariableValue(&setting.UI.Admin.RepoPagingNum, 5)()

	ctx := runOverview(t, "", ownerWithRepos)
	repos := ctx.Data["Repos"].(repo_model.RepositoryList)
	total := ctx.Data["Total"].(int64)

	assert.Len(t, repos, 5, "the page must be capped at the configured page size")
	assert.Greater(t, total, int64(5), "Total must count every repository, not just the current page")
}

// Pagination must return disjoint pages, and page indexes <= 0 must clamp to the
// first page rather than crashing or returning an offset page.
func TestStorageOverviewPagination(t *testing.T) {
	unittest.PrepareTestEnv(t)
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()
	defer test.MockVariableValue(&setting.UI.Admin.RepoPagingNum, 5)()

	page1 := runOverview(t, "?sort=alphabetically&page=1", ownerWithRepos).Data["Repos"].(repo_model.RepositoryList)
	page2 := runOverview(t, "?sort=alphabetically&page=2", ownerWithRepos).Data["Repos"].(repo_model.RepositoryList)
	require.Len(t, page1, 5)
	require.NotEmpty(t, page2)

	ids := make(map[int64]bool, len(page1))
	for _, r := range page1 {
		ids[r.ID] = true
	}
	for _, r := range page2 {
		assert.False(t, ids[r.ID], "page 2 must not repeat repositories from page 1 (repo %d)", r.ID)
	}

	// page=0 and page=-1 must behave like page 1.
	for _, q := range []string{"?sort=alphabetically&page=0", "?sort=alphabetically&page=-1"} {
		clamped := runOverview(t, q, ownerWithRepos).Data["Repos"].(repo_model.RepositoryList)
		assert.Equal(t, repoNames(page1), repoNames(clamped), "%s must clamp to page 1", q)
	}
}

// A user that owns no repositories must still render successfully with an empty
// list (Total == 0), exercising the {{else}} branch of the template.
func TestStorageOverviewNoRepos(t *testing.T) {
	unittest.PrepareTestEnv(t)
	defer test.MockVariableValue(&setting.Quota.Enabled, true)()

	ctx := runOverview(t, "", ownerWithoutRepos)
	assert.Empty(t, ctx.Data["Repos"].(repo_model.RepositoryList))
	assert.Equal(t, int64(0), ctx.Data["Total"].(int64))
}
