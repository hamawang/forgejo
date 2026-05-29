// Copyright 2025 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package convert

import (
	"context"

	actions_model "forgejo.org/models/actions"
	access_model "forgejo.org/models/perm/access"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/actions"
	api "forgejo.org/modules/structs"
)

// ToActionRun convert actions_model.User to api.ActionRun
// the run needs all attributes loaded
func ToActionRun(ctx context.Context, run *actions_model.ActionRun, doer *user_model.User) *api.ActionRun {
	if run == nil {
		return nil
	}

	permissionInRepo, _ := access_model.GetUserRepoPermission(ctx, run.Repo, doer)

	return &api.ActionRun{
		ID:                run.ID,
		Title:             run.Title,
		Repo:              ToRepo(ctx, run.Repo, permissionInRepo),
		WorkflowID:        run.WorkflowID,
		Index:             run.Index,
		TriggerUser:       ToUser(ctx, run.TriggerUser, doer),
		ScheduleID:        run.ScheduleID,
		PrettyRef:         run.PrettyRef(),
		IsRefDeleted:      run.IsRefDeleted,
		CommitSHA:         run.CommitSHA,
		IsForkPullRequest: run.IsForkPullRequest,
		NeedApproval:      run.NeedApproval,
		ApprovedBy:        run.ApprovedBy,
		Event:             run.Event.Event(),
		EventPayload:      run.EventPayload,
		TriggerEvent:      run.TriggerEvent,
		Status:            run.Status.String(),
		Started:           run.Started.AsTime(),
		Stopped:           run.Stopped.AsTime(),
		Created:           run.Created.AsTime(),
		Updated:           run.Updated.AsTime(),
		Duration:          run.Duration(),
		HTMLURL:           run.HTMLURL(),
	}
}

// ToActionArtifact converts an AggregatedArtifact to an API ActionArtifact.
// repoAPIURL is the API URL prefix for the repository (e.g. from Repository.APIURL()).
func ToActionArtifact(repoAPIURL string, art *actions_model.AggregatedArtifact) *api.ActionArtifact {
	return &api.ActionArtifact{
		ID:                 art.ID,
		Name:               art.ArtifactName,
		SizeInBytes:        art.FileSize,
		ArchiveDownloadURL: art.APIDownloadURL(repoAPIURL),
		Expired:            art.Status == actions_model.ArtifactStatusExpired,
		RunID:              art.RunID,
		CreatedAt:          art.CreatedUnix.AsTime(),
		UpdatedAt:          art.UpdatedUnix.AsTime(),
		ExpiresAt:          art.ExpiredUnix.AsTime(),
	}
}

func ToActionRunJob(job *actions_model.ActionRunJob) *api.ActionRunJob {
	if job == nil {
		return nil
	}

	return &api.ActionRunJob{
		ID:      job.ID,
		RunID:   job.RunID,
		Attempt: job.Attempt,
		Handle:  job.Handle,
		RepoID:  job.RepoID,
		OwnerID: job.OwnerID,
		Name:    job.Name,
		Needs:   job.Needs,
		RunsOn:  job.RunsOn,
		TaskID:  job.TaskID,
		Status:  job.Status.String(),
	}
}

// ToActionRunJobWithSteps mirrors ToActionRunJob and additionally populates
// the Steps slice from actions.FullSteps(task), which synthesizes the
// "Set up job" head and "Complete job" tail around the workflow's real
// steps. Pass a nil task to leave Steps empty (e.g. when the job has not
// been picked up by a runner yet).
//
// Caller must have already loaded task.Steps via task.LoadAttributes(ctx)
// (or equivalent); FullSteps does not lazy-load.
func ToActionRunJobWithSteps(job *actions_model.ActionRunJob, task *actions_model.ActionTask) *api.ActionRunJob {
	out := ToActionRunJob(job)
	if out == nil || task == nil {
		return out
	}

	full := actions.FullSteps(task)
	out.Steps = make([]*api.ActionRunJobStep, len(full))
	for i, s := range full {
		out.Steps[i] = &api.ActionRunJobStep{
			Number:  int64(i),
			Name:    s.Name,
			Status:  s.Status.String(),
			Started: s.Started.AsTime(),
			Stopped: s.Stopped.AsTime(),
		}
	}
	return out
}
