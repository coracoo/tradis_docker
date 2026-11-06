package admincli

import (
	"context"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/settings"
	"fmt"
	"io"
	"path/filepath"
	"time"
)

// Public local maintenance CLI; no HTTP endpoint, Docker update or official service.
func runDatabaseCommand(args []string, out io.Writer) error {
	usage := "用法: backend database version|check|checkpoint|backup <目标文件>|migrate --offline|restore <快照文件> --offline|restore-recover --offline"
	if len(args) < 1 {
		return fmt.Errorf("%s", usage)
	}
	if args[0] == "version" && len(args) == 1 {
		_, err := fmt.Fprintln(out, database.SQLiteVersion())
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	path := filepath.Join(settings.GetDataDir(), "data.db")
	switch {
	case args[0] == "restore-recover" && len(args) == 2 && args[1] == "--offline":
		if err := database.RecoverDatabaseRestore(ctx, path); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "中断恢复已回退到原数据库文件。")
		return err
	case args[0] == "check" && len(args) == 1:
		if err := database.CheckDatabase(ctx, path); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "数据库完整性检查通过。")
		return err
	case args[0] == "backup" && len(args) == 2:
		if err := database.BackupDatabase(ctx, path, args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "已生成并校验数据库快照:", args[1])
		return err
	case args[0] == "checkpoint" && len(args) == 1:
		busy, frames, done, err := database.CheckpointDatabase(ctx, path)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "PASSIVE checkpoint: busy=%d frames=%d checkpointed=%d\n", busy, frames, done)
		return err
	case args[0] == "migrate" && len(args) == 2 && args[1] == "--offline":
		if err := database.InitDB(path); err != nil {
			return err
		}
		if err := database.Close(); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "数据库备份、迁移和校验完成。")
		return err
	case args[0] == "restore" && len(args) == 3 && args[2] == "--offline":
		original, err := database.RestoreDatabase(ctx, path, args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "数据库快照已恢复，原数据库与 WAL/SHM 保留于:", original)
		return err
	default:
		return fmt.Errorf("%s；迁移和恢复前必须停止所有共用 data 的面板实例", usage)
	}
}
