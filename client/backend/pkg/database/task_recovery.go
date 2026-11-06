package database

import (
	"context"
	"errors"
)

// InterruptLocalTask only settles an unfinished local record. A terminal result
// written by the worker always wins. It never launches or undoes Docker work.
func InterruptLocalTask(id, message string) error {
	if db == nil {
		return errors.New("数据库连接未初始化")
	}
	_, err := db.Exec(`UPDATE tasks SET status='error', error=?, updated_at=CURRENT_TIMESTAMP
		WHERE id=? AND environment_id=? AND status IN ('pending','running')`, message, id, LocalEnvironmentID)
	return err
}

// RecoverOrdinaryTasks runs before schedulers and HTTP admission. Resumable
// Agent/Deployment Jobs, migrations, remote and unknown task types are excluded.
func RecoverOrdinaryTasks(ctx context.Context) (int64, error) {
	if db == nil {
		return 0, errors.New("数据库连接未初始化")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := recoverEditionTasks(ctx, tx); err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='error', error=?, updated_at=CURRENT_TIMESTAMP
		WHERE environment_id=? AND status IN ('pending','running') AND
		(type IN ('compose_deploy','compose_start','compose_stop','compose_kill','compose_restart','compose_down','compose_remove','compose_build','compose_update','compose_git_import','compose_git_sync','appstore_deploy','container_update','image_pull','docker_cleanup')
		OR (type GLOB 'scheduled_job_[0-9]*' AND type NOT GLOB 'scheduled_job_*[^0-9]*'
			AND id GLOB ('scheduled-' || substr(type, 15) || '-[0-9]*')))`,
		"服务重启中断了此任务，请核对执行结果后重试", LocalEnvironmentID)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE scheduled_jobs SET last_status='failed'
		WHERE environment_id=? AND last_task_id IN (SELECT id FROM tasks WHERE environment_id=? AND status='error') AND last_status IN ('pending','running')`, LocalEnvironmentID, LocalEnvironmentID); err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return count, tx.Commit()
}
