// Copyright 2024 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package shared

import (
	"html/template"
	"net/http"

	"forgejo.org/models/db"
	quota_model "forgejo.org/models/quota"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/modules/base"
	"forgejo.org/modules/optional"
	"forgejo.org/modules/setting"
	"forgejo.org/services/context"
)

// StorageOverview render a size overview of the user, as well as relevant
// quota limits of the instance.
func StorageOverview(ctx *context.Context, userID int64, tpl base.TplName) {
	if !setting.Quota.Enabled {
		ctx.NotFound("MustEnableQuota", nil)
		return
	}
	ctx.Data["Title"] = ctx.Tr("settings.storage_overview")
	ctx.Data["PageIsStorageOverview"] = true

	ctx.Data["Color"] = func(subject quota_model.LimitSubject) float64 {
		return float64(subject) * 137.50776405003785 // Golden angle.
	}

	ctx.Data["PrettySubject"] = func(subject quota_model.LimitSubject) template.HTML {
		switch subject {
		case quota_model.LimitSubjectSizeAll:
			return ctx.Locale.Tr("settings.quota.sizes.all")
		case quota_model.LimitSubjectSizeReposAll:
			return ctx.Locale.Tr("settings.quota.sizes.repos.all")
		case quota_model.LimitSubjectSizeReposPublic:
			return ctx.Locale.Tr("settings.quota.sizes.repos.public")
		case quota_model.LimitSubjectSizeReposPrivate:
			return ctx.Locale.Tr("settings.quota.sizes.repos.private")
		case quota_model.LimitSubjectSizeGitAll:
			return ctx.Locale.Tr("settings.quota.sizes.git.all")
		case quota_model.LimitSubjectSizeGitLFS:
			return ctx.Locale.Tr("settings.quota.sizes.git.lfs")
		case quota_model.LimitSubjectSizeAssetsAll:
			return ctx.Locale.Tr("settings.quota.sizes.assets.all")
		case quota_model.LimitSubjectSizeAssetsAttachmentsAll:
			return ctx.Locale.Tr("settings.quota.sizes.assets.attachments.all")
		case quota_model.LimitSubjectSizeAssetsAttachmentsIssues:
			return ctx.Locale.Tr("settings.quota.sizes.assets.attachments.issues")
		case quota_model.LimitSubjectSizeAssetsAttachmentsReleases:
			return ctx.Locale.Tr("settings.quota.sizes.assets.attachments.releases")
		case quota_model.LimitSubjectSizeAssetsArtifacts:
			return ctx.Locale.Tr("settings.quota.sizes.assets.artifacts")
		case quota_model.LimitSubjectSizeAssetsPackagesAll:
			return ctx.Locale.Tr("settings.quota.sizes.assets.packages.all")
		case quota_model.LimitSubjectSizeWiki:
			return ctx.Locale.Tr("settings.quota.sizes.wiki")
		default:
			panic("unrecognized subject: " + subject.String())
		}
	}

	sizeUsed, err := quota_model.GetUsedForUser(ctx, userID)
	if err != nil {
		ctx.ServerError("GetUsedForUser", err)
		return
	}
	ctx.Data["SizeUsed"] = sizeUsed

	quotaGroups, err := quota_model.GetGroupsForUser(ctx, userID)
	if err != nil {
		ctx.ServerError("GetGroupsForUser", err)
		return
	}
	if len(quotaGroups) == 0 {
		quotaGroups = append(quotaGroups, &quota_model.Group{
			Name: "Global quota",
			Rules: []quota_model.Rule{
				{
					Name:     "Default",
					Limit:    setting.Quota.Default.Total,
					Subjects: quota_model.LimitSubjects{quota_model.LimitSubjectSizeAll},
				},
			},
		},
		)
	}
	ctx.Data["QuotaGroups"] = quotaGroups

	// Repository list with pagination and sort
	sortOrder := ctx.FormString("sort")
	if _, ok := repo_model.OrderByFlatMap[sortOrder]; !ok {
		sortOrder = "reversegitsize"
	}
	ctx.Data["SortType"] = sortOrder

	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}

	pageSize := setting.UI.Admin.RepoPagingNum
	repos, count, err := repo_model.SearchRepository(ctx, &repo_model.SearchRepoOptions{
		ListOptions: db.ListOptions{
			Page:     page,
			PageSize: pageSize,
		},
		Actor:       ctx.Doer,
		OwnerID:     userID,
		OrderBy:     repo_model.OrderByFlatMap[sortOrder],
		AllPublic:   false,
		Collaborate: optional.Some(false), // storage overview lists only owned repositories, matching quota accounting
		Private:     true,                 // include the owner's private repositories
	})
	if err != nil {
		ctx.ServerError("SearchRepository", err)
		return
	}
	ctx.Data["Repos"] = repos
	ctx.Data["Total"] = count

	pager := context.NewPagination(int(count), pageSize, page, 5)
	pager.SetDefaultParams(ctx)
	pager.AddParamString("sort", sortOrder)
	ctx.Data["Page"] = pager

	ctx.HTML(http.StatusOK, tpl)
}
