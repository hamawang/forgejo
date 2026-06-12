// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package context

import (
	"fmt"
	"net/http"

	project_model "forgejo.org/models/project"
	"forgejo.org/models/unit"
)

func ReqValidAndConsistentProjectIDAndSetData(ctx *Context, projectID int64) {
	project, status, err := ValidateProjectID(ctx, projectID)
	if err != nil {
		ctx.Error(status, err.Error())
		return
	}
	ReqValidAndConsistentProjectAndSetData(ctx, project)
}

func ReqValidAndConsistentProjectAndSetData(ctx *Context, project *project_model.Project) {
	ReqValidAndConsistentProject(ctx, project)
	if ctx.Written() {
		return
	}
	ctx.Data["Project"] = project
	ctx.Data["project_id"] = project.ID
}

func ReqValidAndConsistentProject(ctx *Context, project *project_model.Project) {
	if status, err := ValidateProjectConsistency(ctx, project); err != nil {
		ctx.Error(status, err.Error())
		return
	}
}

func ReqProjectIDAssignableToIssue(ctx *Context, projectID int64) {
	project, status, err := ValidateProjectID(ctx, projectID)
	if err != nil {
		ctx.Error(status, err.Error())
		return
	}
	ReqProjectAssignableToIssue(ctx, project)
}

func ReqProjectAssignableToIssue(ctx *Context, project *project_model.Project) {
	ReqValidAndConsistentProject(ctx, project)
	if ctx.Written() {
		return
	}
	status, err := ValidateProjectAssignableToIssue(ctx, project)
	if err != nil {
		ctx.Error(status, err.Error())
	}
}

func ValidateProjectConsistency(ctx *Context, project *project_model.Project) (int, error) {
	if project.RepoID != ctx.Repo.Repository.ID && project.OwnerID != ctx.Repo.Repository.OwnerID {
		return http.StatusNotFound, fmt.Errorf("project %d does not belong", project.ID)
	}
	return http.StatusOK, nil
}

func ValidateProjectID(ctx *Context, projectID int64) (*project_model.Project, int, error) {
	project, err := project_model.GetProjectByID(ctx, projectID)
	if err != nil {
		return nil, http.StatusNotFound, fmt.Errorf("project %d is not found", projectID)
	}
	return project, http.StatusOK, nil
}

func ValidateProjectIDAssignableToIssue(ctx *Context, projectID int64) (*project_model.Project, int, error) {
	project, status, err := ValidateProjectID(ctx, projectID)
	if err != nil {
		return project, status, err
	}
	status, err = ValidateProjectAssignableToIssue(ctx, project)
	return project, status, err
}

func ValidateProjectAssignableToIssue(ctx *Context, project *project_model.Project) (int, error) {
	switch project.Type {
	case project_model.TypeRepository:
		if !ctx.Repo.Repository.UnitEnabled(ctx, unit.TypeProjects) {
			return http.StatusNotFound, fmt.Errorf("repository projects are disabled")
		}
		if !ctx.Repo.CanRead(unit.TypeProjects) {
			return http.StatusForbidden, fmt.Errorf("doesn't have permissions to read repository projects")
		}
		if !ctx.Repo.CanWrite(unit.TypeIssues) {
			return http.StatusForbidden, fmt.Errorf("doesn't have permissions to read repository projects")
		}
	case project_model.TypeOrganization:
		if !ctx.Org.CanReadUnit(ctx, unit.TypeProjects) {
			return http.StatusForbidden, fmt.Errorf("doesn't have permissions to read the owner projects")
		}
		if !ctx.Org.CanWriteUnit(ctx, unit.TypeIssues) {
			return http.StatusForbidden, fmt.Errorf("doesn't have permissions to write the repository issues and set the project")
		}
	case project_model.TypeIndividual:
		if !ctx.Repo.CanWrite(unit.TypeIssues) {
			return http.StatusForbidden, fmt.Errorf("doesn't have permissions to write the repository issues and set the project")
		}
	}
	return http.StatusOK, nil
}
