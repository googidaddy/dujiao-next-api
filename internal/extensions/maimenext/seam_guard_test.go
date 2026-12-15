package maimenext

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestMaimenExtensionSeamsStayDecoupled 守护 2026-12-13 确立的「Maimen 外挂解耦缝隙（Extension Seams）」架构。
//
// 本测试放在 internal/extensions/maimenext/ 内，避免触碰上游 internal/architecture/ 的 51 文件预算，
// 同时在每次 go test ./... 与 CI 构建中强制校验：
//  1. 上游路由装配文件（routes_storefront.go / routes_admin.go）只经 maimenext.* 单点挂载，不得直接耦合定制模块；
//  2. 上游支付同步回调包（internal/modules/payment/transport/http/callback/）保持零定制耦合，保障 git merge upstream 零冲突。
func TestMaimenExtensionSeamsStayDecoupled(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve seam_guard_test.go path")
	}
	repositoryRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))

	forbiddenDirectRouteImports := []string{
		`"github.com/dujiao-next/internal/modules/supplypool`,
		`"github.com/dujiao-next/internal/bootstrap/agentworkspace`,
	}
	for _, routeFile := range []string{"routes_storefront.go", "routes_admin.go"} {
		fullPath := filepath.Join(repositoryRoot, "internal", "app", "httpserver", routeFile)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("read %s: %v", routeFile, err)
		}
		text := string(raw)
		for _, badImport := range forbiddenDirectRouteImports {
			if strings.Contains(text, badImport) {
				t.Errorf("%s directly imports Maimen extension module %s; mount via internal/extensions/maimenext instead", routeFile, badImport)
			}
		}
	}

	callbackDir := filepath.Join(repositoryRoot, "internal", "modules", "payment", "transport", "http", "callback")
	entries, err := os.ReadDir(callbackDir)
	if err != nil {
		t.Fatalf("read callback transport directory: %v", err)
	}
	forbiddenCallbackImports := []string{
		`"github.com/dujiao-next/internal/extensions/maimenext`,
		`"github.com/dujiao-next/internal/cache`,
		`"github.com/redis/go-redis`,
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(callbackDir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		text := string(raw)
		for _, bad := range forbiddenCallbackImports {
			if strings.Contains(text, bad) {
				t.Errorf("upstream callback file %s imports %s; keep Maimen callback guards in internal/extensions/maimenext", entry.Name(), bad)
			}
		}
	}
}
