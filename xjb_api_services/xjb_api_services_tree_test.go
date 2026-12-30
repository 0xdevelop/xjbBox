package xjb_api_services

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// 结构体名字可以调整，库表名是既有部署的数据契约，不能跟着变。
func TestTableNamesAreStable(t *testing.T) {
	db := openSDKTestDB(t)
	if err := StartAPIServices(XJBAPIOptions{ServerName: "tables", API: &XJBAPIConfig{}, DB: db}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(StopApiServices)
	assertTables(t, db, "async_task_steps", "async_tasks", "auth_api_keys", "auth_sessions", "auth_verify_codes", "users")
}

// 宿主在 GORM 上配置的表前缀必须继续生效。
func TestTablePrefixOfTheHostIsKept(t *testing.T) {
	db := openSDKTestDB(t)
	db.NamingStrategy = schema.NamingStrategy{TablePrefix: "api_"}
	if err := StartAPIServices(XJBAPIOptions{ServerName: "tables", API: &XJBAPIConfig{}, DB: db}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(StopApiServices)
	assertTables(t, db, "api_async_task_steps", "api_async_tasks", "api_auth_api_keys", "api_auth_sessions", "api_auth_verify_codes", "api_users")
}

func assertTables(t *testing.T, db *gorm.DB, want ...string) {
	t.Helper()
	all, err := db.Migrator().GetTables()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(all))
	for _, name := range all {
		if !strings.HasPrefix(name, "sqlite_") {
			got = append(got, name)
		}
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tables = %v, want %v", got, want)
	}
}

// 包树约定：子目录名以父目录名开头，包名等于目录名，文件名以包名开头，入口包只装配直属子包。
func TestPackageTreeConvention(t *testing.T) {
	const modulePrefix = "github.com/0xdevelop/xjbBox/xjb_api_services/"
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == "." {
			return walkErr
		}
		parent := filepath.Base(filepath.Dir(path))
		if entry.IsDir() {
			if parent == "." {
				parent = "xjb_api"
			}
			if !strings.HasPrefix(entry.Name(), parent+"_") {
				t.Errorf("directory %s is not named after its parent %s", path, parent)
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		if parent == "." {
			parent = "xjb_api_services"
			for _, imported := range file.Imports {
				child := strings.TrimPrefix(strings.Trim(imported.Path.Value, `"`), modulePrefix)
				if !strings.HasSuffix(path, "_test.go") && strings.HasPrefix(child, "xjb_api_") && strings.Contains(child, "/") {
					t.Errorf("%s assembles %s directly, go through its parent package", path, child)
				}
			}
		}
		// 示例放在外部测试包，和宿主一样只能用导出的入口。
		packageName := strings.TrimSuffix(file.Name.Name, "_test")
		if packageName != parent {
			t.Errorf("%s declares package %s, want %s", path, file.Name.Name, parent)
		}
		// 生成文件以 .proto 源文件命名。
		if !strings.HasSuffix(path, ".pb.go") && !strings.HasPrefix(entry.Name(), parent) {
			t.Errorf("file %s is not named after its package", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
