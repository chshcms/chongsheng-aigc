package ai

import (
	"context"
	"fmt"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/queue"
	"gorm.io/gorm"
)

// 任务巡检参数：服务重启或进程异常后，排队任务重新投递，中断任务判定失败并释放预扣。
const (
	taskPatrolInterval = 2 * time.Minute
	taskPatrolFirstRun = 30 * time.Second
	taskQueuedStale    = 10 * time.Minute
	taskRunningStale   = 15 * time.Minute
	taskCancelingStale = 5 * time.Minute
)

// runTaskJanitor 启动周期巡检，跟随进程生命周期退出。
func (s *Service) runTaskJanitor(ctx context.Context) {
	timer := time.NewTimer(taskPatrolFirstRun)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.patrolTasks(ctx)
			timer.Reset(taskPatrolInterval)
		}
	}
}

// patrolTasks 巡检一次：共享库扫描全部站点行；独立 schema / 独立库按站点数据源逐库执行，
// 覆盖停滞的排队、运行、取消中任务，并重试执行成功但结算失败的待结算任务。
func (s *Service) patrolTasks(ctx context.Context) {
	now := nowUTC()
	if s.tenants != nil {
		err := s.tenants.ForEachTenantDB(ctx, func(tc *core.TenantContext, db *gorm.DB) error {
			if tc == nil {
				s.patrolDB(core.WithPlatform(ctx), func() *gorm.DB { return s.db.WithContext(core.WithPlatform(ctx)) }, now)
				return nil
			}
			pctx := core.WithTenant(ctx, tc)
			s.patrolDB(pctx, func() *gorm.DB { return db.WithContext(pctx) }, now)
			return nil
		})
		if err == nil {
			return
		}
	}
	s.patrolDB(core.WithPlatform(ctx), func() *gorm.DB { return s.db.WithContext(core.WithPlatform(ctx)) }, now)
}

// patrolDB 巡检单个数据源中的任务。
func (s *Service) patrolDB(ctx context.Context, base func() *gorm.DB, now time.Time) {
	// 待结算重试：生成已成功但计费失败的任务，重试结算或达到上限释放预扣。
	var pending []GenerationTask
	if err := base().Where("status = ? AND billing_status = ? AND updated_at < ?", TaskSucceeded, BillingPending, now.Add(-taskBillingRetryAfter)).
		Order("updated_at asc").Limit(50).Find(&pending).Error; err == nil {
		for _, task := range pending {
			s.settleTaskBilling(s.taskCtx(ctx, task.TenantID), task.ID)
		}
	}

	var queued []GenerationTask
	if err := base().Where("status = ? AND updated_at < ?", TaskQueued, now.Add(-taskQueuedStale)).
		Order("updated_at asc").Limit(50).Find(&queued).Error; err == nil {
		for _, task := range queued {
			if task.Attempts >= 3 {
				s.failStaleTask(ctx, base(), task, "任务排队超时，已自动终止，请重新发起")
				continue
			}
			// 抢占式更新，避免多实例重复投递同一任务。
			res := base().Model(&GenerationTask{}).
				Where("id = ? AND status = ? AND updated_at < ?", task.ID, TaskQueued, now.Add(-taskQueuedStale)).
				Updates(map[string]any{"attempts": task.Attempts + 1, "updated_at": now})
			if res.Error != nil || res.RowsAffected == 0 {
				continue
			}
			s.requeueTask(ctx, base(), task)
		}
	}

	var running []GenerationTask
	if err := base().Where("status = ? AND updated_at < ?", TaskRunning, now.Add(-taskRunningStale)).
		Order("updated_at asc").Limit(50).Find(&running).Error; err == nil {
		for _, task := range running {
			// 任何已拿到上游任务 ID 的异步任务都能凭查询结果收敛，不能按时间直接判失败：
			// 重新投递恢复查询，由上游返回成功或失败后再收敛（不限定具体能力，兼容后续新增的异步能力）。
			if task.UpstreamJobID != "" {
				if task.Attempts >= 20 {
					s.failStaleTask(ctx, base(), task, "任务长时间未取到上游结果，已自动终止，请重新发起")
					continue
				}
				res := base().Model(&GenerationTask{}).
					Where("id = ? AND status = ? AND updated_at < ?", task.ID, TaskRunning, now.Add(-taskRunningStale)).
					Updates(map[string]any{"attempts": task.Attempts + 1, "updated_at": now})
				if res.Error == nil && res.RowsAffected > 0 {
					s.requeueTask(ctx, base(), task)
				}
				continue
			}
			// 无法查询上游（未拿到任务 ID 或同步类任务）才判定中断。
			s.failStaleTask(ctx, base(), task, "任务执行中断（服务重启或进程异常），已自动终止并退回预扣，请重新发起")
		}
	}

	var canceling []GenerationTask
	if err := base().Where("status = ? AND updated_at < ?", TaskCanceling, now.Add(-taskCancelingStale)).
		Limit(50).Find(&canceling).Error; err == nil {
		for _, task := range canceling {
			res := base().Model(&GenerationTask{}).
				Where("id = ? AND status = ?", task.ID, TaskCanceling).
				Updates(map[string]any{"status": TaskCanceled, "updated_at": nowUTC()})
			if res.Error == nil && res.RowsAffected > 0 {
				s.releaseHold(s.taskCtx(ctx, task.TenantID), task.RequestID)
				cleanupTaskStagedRefs(task.ID)
			}
		}
	}
}

// requeueTask 重新投递任务；队列不可用时退回进程内执行。
func (s *Service) requeueTask(ctx context.Context, db *gorm.DB, task GenerationTask) {
	jctx := s.taskCtx(ctx, task.TenantID)
	queueName, taskType := "", ""
	switch task.Capability {
	case CapImage:
		queueName, taskType = queue.QueueImage, TaskTypeImage
	case CapVideo:
		queueName, taskType = queue.QueueVideo, TaskTypeVideo
	case CapDigitalHuman, CapRealtimeDigitalHuman:
		queueName, taskType = queue.QueueVideo, TaskTypeDigitalHuman
	default:
		// 已拿到上游任务 ID 的任务即使暂无对应执行器也不能按时间判失败，
		// 保持 running 等待后续恢复；连续多轮仍无法恢复时由巡检的尝试次数上限收敛。
		if task.UpstreamJobID != "" {
			return
		}
		s.failStaleTask(ctx, db, task, "任务类型无法恢复，请重新发起")
		return
	}
	if s.q != nil && s.q.Enabled() {
		if err := s.q.Enqueue(jctx, queueName, taskType, map[string]string{"taskId": task.ID}); err == nil {
			return
		}
	}
	go func() {
		switch task.Capability {
		case CapImage:
			s.executeImage(jctx, task.ID)
		case CapVideo:
			s.executeVideo(jctx, task.ID)
		case CapDigitalHuman, CapRealtimeDigitalHuman:
			s.executeDigitalHuman(jctx, task.ID)
		}
	}()
}

// failStaleTask 将中断任务收敛为失败，并退回预扣占用。
func (s *Service) failStaleTask(ctx context.Context, db *gorm.DB, task GenerationTask, message string) {
	tctx := s.taskCtx(ctx, task.TenantID)
	res := db.Model(&GenerationTask{}).
		Where("id = ? AND status IN ?", task.ID, []string{TaskQueued, TaskRunning, TaskProcessing}).
		Updates(map[string]any{
			"status":     TaskFailed,
			"error_code": fmt.Sprintf("%d", core.CodeAIUnavailable),
			"error_msg":  message,
			"updated_at": nowUTC(),
		})
	if res.Error != nil || res.RowsAffected == 0 {
		return
	}
	s.releaseHold(tctx, task.RequestID)
	cleanupTaskStagedRefs(task.ID)
}

// taskCtx 为指定站点恢复租户上下文，确保后续数据库/队列操作落在正确站点。
func (s *Service) taskCtx(ctx context.Context, tenantID string) context.Context {
	if s.tenants == nil || tenantID == "" {
		return ctx
	}
	if tc, err := s.tenants.PlatformContext(ctx, tenantID); err == nil && tc != nil {
		return core.WithTenant(ctx, tc)
	}
	return ctx
}
