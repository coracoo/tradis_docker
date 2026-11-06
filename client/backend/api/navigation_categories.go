package api

// Public / Community-shared: local navigation categories in the existing settings store.
import (
	"context"
	"database/sql"
	"dockerpanel/backend/pkg/database"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const navigationCategoriesKey = "navigation_categories_v1"

var errNavigationCategoryConflict = errors.New("分类已存在或不存在，请刷新后重试")

type navigationCategoryReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readNavigationCategories(ctx context.Context, db navigationCategoryReader) ([]string, error) {
	var raw string
	saved := []string{}
	err := db.QueryRowContext(ctx, "SELECT value FROM global_settings WHERE key = ?", navigationCategoriesKey).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			return nil, err
		}
	}
	rows, err := db.QueryContext(ctx, "SELECT DISTINCT category FROM navigation_items WHERE TRIM(COALESCE(category, '')) != ''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		saved = append(saved, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	unique := map[string]bool{}
	result := []string{}
	for _, name := range saved {
		name = strings.TrimSpace(name)
		if name != "" && !unique[name] {
			unique[name] = true
			result = append(result, name)
		}
	}
	sort.Strings(result)
	return result, nil
}

func validNavigationCategory(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 60 && !strings.ContainsFunc(name, unicode.IsControl)
}

func mutateNavigationCategory(ctx context.Context, db *sql.DB, action, name, replacement string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	names, err := readNavigationCategories(ctx, tx)
	if err != nil {
		return err
	}
	exists, duplicate := false, false
	for _, item := range names {
		exists = exists || item == name
		// A case-only rename is still the same category. Other categories keep
		// the existing case-insensitive uniqueness rule.
		if action == "create" || item != name {
			duplicate = duplicate || strings.EqualFold(item, replacement)
		}
	}
	if action == "create" && (exists || duplicate) || action != "create" && !exists || action == "rename" && duplicate {
		return errNavigationCategoryConflict
	}
	next := []string{}
	for _, item := range names {
		if item != name {
			next = append(next, item)
		}
	}
	if action != "delete" {
		next = append(next, replacement)
	}
	if action != "create" {
		// Category reads normalize legacy whitespace, so mutations must update
		// every corresponding raw value too, including Unicode whitespace.
		rows, readErr := tx.QueryContext(ctx, "SELECT DISTINCT category FROM navigation_items WHERE category IS NOT NULL")
		if readErr != nil {
			return readErr
		}
		var originals []string
		for rows.Next() {
			var original string
			if err = rows.Scan(&original); err != nil {
				rows.Close()
				return err
			}
			if strings.TrimSpace(original) == name {
				originals = append(originals, original)
			}
		}
		err = rows.Err()
		rows.Close() // Release the cursor before writing on this transaction.
		if err != nil {
			return err
		}
		for _, original := range originals {
			if _, err = tx.ExecContext(ctx, "UPDATE navigation_items SET category = ?, updated_at = CURRENT_TIMESTAMP WHERE category = ?", replacement, original); err != nil {
				return err
			}
		}
	}
	sort.Strings(next)
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO global_settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", navigationCategoriesKey, string(data)); err != nil {
		return err
	}
	return tx.Commit()
}

func listNavigationCategories(c *gin.Context) {
	names, err := readNavigationCategories(c.Request.Context(), database.GetDB())
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取分类失败", err)
		return
	}
	c.JSON(http.StatusOK, names)
}
func createNavigationCategory(c *gin.Context) { writeNavigationCategory(c, "create") }
func renameNavigationCategory(c *gin.Context) { writeNavigationCategory(c, "rename") }
func removeNavigationCategory(c *gin.Context) { writeNavigationCategory(c, "delete") }
func writeNavigationCategory(c *gin.Context, action string) {
	var input struct {
		Name    string `json:"name"`
		NewName string `json:"newName"`
	}
	if action == "delete" {
		input.Name = c.Query("name")
	} else if err := c.ShouldBindJSON(&input); err != nil {
		respondError(c, http.StatusBadRequest, "分类信息无效", nil)
		return
	}
	name, replacement := strings.TrimSpace(input.Name), strings.TrimSpace(input.NewName)
	if action == "create" {
		replacement = name
	}
	if !validNavigationCategory(name) || action != "delete" && !validNavigationCategory(replacement) {
		respondError(c, http.StatusBadRequest, "分类名称需为 1–60 个字符，且不含控制字符", nil)
		return
	}
	err := mutateNavigationCategory(c.Request.Context(), database.GetDB(), action, name, replacement)
	if errors.Is(err, errNavigationCategoryConflict) {
		respondError(c, http.StatusConflict, err.Error(), nil)
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "保存分类失败", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
