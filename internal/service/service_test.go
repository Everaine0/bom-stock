package service

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"bom-stock/internal/db"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "bom_stock.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return New(d, dir)
}

func mustCreateComponent(t *testing.T, svc *Service, name, footprint, category string, price float64) int64 {
	t.Helper()
	id, err := svc.CreateComponent(context.Background(), ComponentInput{
		Name: name, Footprint: footprint, Category: category, UnitPrice: price,
	})
	if err != nil {
		t.Fatalf("create component %q: %v", name, err)
	}
	return id
}

func mustCreateProject(t *testing.T, svc *Service, name string, boards int, loss *float64, other float64) int64 {
	t.Helper()
	id, err := svc.CreateProject(context.Background(), ProjectInput{
		Name: name, BoardCount: boards, LossRatio: loss, OtherCost: other,
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return id
}

func mustUpload(t *testing.T, svc *Service, pid int64, csv string) *BOMResult {
	t.Helper()
	res, err := svc.UploadBOM(context.Background(), pid, "bom.csv", []byte(csv))
	if err != nil {
		t.Fatalf("upload bom: %v", err)
	}
	return res
}

func mustDetail(t *testing.T, svc *Service, pid int64) *ProjectDetail {
	t.Helper()
	d, err := svc.GetProjectDetail(context.Background(), pid)
	if err != nil {
		t.Fatalf("get project detail: %v", err)
	}
	return d
}

func findItem(t *testing.T, detail *ProjectDetail, designator string) *ProjectItem {
	t.Helper()
	for i := range detail.Items {
		if detail.Items[i].Designator == designator {
			return &detail.Items[i]
		}
	}
	t.Fatalf("item with designator %q not found in %+v", designator, detail.Items)
	return nil
}

func findComponent(t *testing.T, svc *Service, name string) *Component {
	t.Helper()
	list, err := svc.ListComponents(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i]
		}
	}
	t.Fatalf("component %q not found", name)
	return nil
}

func expectAPIError(t *testing.T, err error, status int, contains string) {
	t.Helper()
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected APIError, got %v", err)
	}
	if apiErr.Status != status {
		t.Fatalf("status = %d, want %d (%s)", apiErr.Status, status, apiErr.Detail)
	}
	if contains != "" && !strings.Contains(apiErr.Detail, contains) {
		t.Fatalf("detail %q does not contain %q", apiErr.Detail, contains)
	}
}

func TestProjectLifecycleAndCostAccounting(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	compA := mustCreateComponent(t, svc, "10k", "R0603", "电阻", 0.5)
	compB := mustCreateComponent(t, svc, "0.1uF", "C0603", "电容", 1.0)
	if _, err := svc.AdjustStock(ctx, compA, 10, "initial"); err != nil {
		t.Fatal(err)
	}
	_ = compB

	zero := 0.0
	pid := mustCreateProject(t, svc, "第一单", 2, &zero, 2)

	bomCSV := "Name,Designator,Footprint,Quantity\n" +
		"10k,\"R1,R2\",R0603,2\n" +
		"0.1uF,C1,C0603,1\n" +
		"LM358,U1,SOP-8,1\n" +
		"LM358,U2,SOP-8,1\n"
	upload := mustUpload(t, svc, pid, bomCSV)
	if upload.Matched != 2 || upload.Total != 4 {
		t.Fatalf("upload = %+v, want matched 2 total 4", upload)
	}

	missing, err := svc.CreateMissingComponents(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	if missing.Created != 1 || missing.Bound != 2 {
		t.Fatalf("create-missing = %+v, want created 1 bound 2", missing)
	}

	lm := findComponent(t, svc, "LM358")
	if err := svc.UpdateComponent(ctx, lm.ID, ComponentInput{
		Name: lm.Name, Footprint: lm.Footprint, Category: lm.Category,
		Aliases: lm.AliasList, UnitPrice: 0.25, Note: lm.Note, Location: lm.Location, Threshold: lm.Threshold,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdjustStock(ctx, lm.ID, 5, "restock"); err != nil {
		t.Fatal(err)
	}

	detail, err := svc.ConfirmProject(ctx, pid)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if detail.Project.Status != "in_progress" {
		t.Fatalf("status = %s", detail.Project.Status)
	}
	if detail.ShortageTotal != 2 {
		t.Fatalf("shortage_total = %d, want 2", detail.ShortageTotal)
	}
	itemA := findItem(t, detail, "R1,R2")
	if itemA.Needed != 4 || itemA.Occupied != 4 {
		t.Fatalf("A needed/occupied = %d/%d, want 4/4", itemA.Needed, itemA.Occupied)
	}
	if math.Abs(itemA.AllocatedCost-2.0) > 1e-9 {
		t.Fatalf("A allocated = %v, want 2.0", itemA.AllocatedCost)
	}
	itemCap := findItem(t, detail, "C1")
	if itemCap.Needed != 2 || itemCap.Occupied != 0 || itemCap.Shortage != 2 {
		t.Fatalf("cap item = %+v", itemCap)
	}
	lm1 := findItem(t, detail, "U1")
	lm2 := findItem(t, detail, "U2")
	if lm1.Occupied != 2 || lm2.Occupied != 2 {
		t.Fatalf("LM rows occupied = %d/%d, want 2/2", lm1.Occupied, lm2.Occupied)
	}
	if math.Abs(lm1.AllocatedCost-0.5) > 1e-9 || math.Abs(lm2.AllocatedCost-0.5) > 1e-9 {
		t.Fatalf("LM allocated = %v/%v, want 0.5", lm1.AllocatedCost, lm2.AllocatedCost)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 6 {
		t.Fatalf("10k stock = %d, want 6", got)
	}
	if got := findComponent(t, svc, "LM358").Qty; got != 1 {
		t.Fatalf("LM358 stock = %d, want 1", got)
	}

	// First purchase over-covers the shortage: only cover*price is allocated.
	detail, err = svc.PurchaseItems(ctx, pid, PurchaseInput{Items: []PurchaseItemInput{
		{ItemID: itemCap.ID, Qty: 3, UnitPrice: 2.0},
	}})
	if err != nil {
		t.Fatalf("purchase: %v", err)
	}
	itemCap = findItem(t, detail, "C1")
	if itemCap.Occupied != 2 || itemCap.Shortage != 0 {
		t.Fatalf("after purchase cap item = %+v", itemCap)
	}
	if math.Abs(itemCap.AllocatedCost-4.0) > 1e-9 {
		t.Fatalf("cap allocated = %v, want 4.0 (only cover*price)", itemCap.AllocatedCost)
	}
	if itemCap.Bought != 3 || math.Abs(itemCap.BoughtCost-6.0) > 1e-9 {
		t.Fatalf("cap bought = %d/%v, want 3/6", itemCap.Bought, itemCap.BoughtCost)
	}
	capComp := findComponent(t, svc, "0.1uF")
	if capComp.Qty != 1 || math.Abs(capComp.UnitPrice-2.0) > 1e-9 {
		t.Fatalf("cap stock/price = %d/%v, want 1/2", capComp.Qty, capComp.UnitPrice)
	}

	// Second purchase has no shortage: surplus goes to stock, weighted average.
	detail, err = svc.PurchaseItems(ctx, pid, PurchaseInput{Items: []PurchaseItemInput{
		{ItemID: itemCap.ID, Qty: 2, UnitPrice: 4.0},
	}})
	if err != nil {
		t.Fatalf("second purchase: %v", err)
	}
	itemCap = findItem(t, detail, "C1")
	if math.Abs(itemCap.AllocatedCost-4.0) > 1e-9 {
		t.Fatalf("allocated changed on over-purchase: %v", itemCap.AllocatedCost)
	}
	if itemCap.Bought != 5 || math.Abs(itemCap.BoughtCost-14.0) > 1e-9 {
		t.Fatalf("cap bought after second purchase = %d/%v", itemCap.Bought, itemCap.BoughtCost)
	}
	capComp = findComponent(t, svc, "0.1uF")
	if capComp.Qty != 3 {
		t.Fatalf("cap stock = %d, want 3", capComp.Qty)
	}
	wantAvg := (1.0*2.0 + 2.0*4.0) / 3.0
	if math.Abs(capComp.UnitPrice-wantAvg) > 1e-9 {
		t.Fatalf("weighted price = %v, want %v", capComp.UnitPrice, wantAvg)
	}

	detail, err = svc.CompleteProject(ctx, pid)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if detail.Project.Status != "completed" || detail.Project.CompletedAt == nil {
		t.Fatalf("project not completed: %+v", detail.Project)
	}

	revenue := 20.0
	if _, err := svc.SetRevenue(ctx, pid, &revenue); err != nil {
		t.Fatal(err)
	}

	stats, err := svc.StatsOverview(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Occupied != 0 {
		t.Fatalf("stats occupied = %d, want 0 (completed projects excluded)", stats.Occupied)
	}
	if stats.Consumed != 10 {
		t.Fatalf("stats consumed = %d, want 10", stats.Consumed)
	}
	// allocated 2.0 + 0.5 + 0.5 + 4.0 = 7.0, plus other_cost 2.
	if math.Abs(stats.CostCompleted-9.0) > 1e-9 || math.Abs(stats.CostActive-9.0) > 1e-9 {
		t.Fatalf("cost_completed/cost_active = %v/%v, want 9/9", stats.CostCompleted, stats.CostActive)
	}
	if math.Abs(stats.Revenue-20) > 1e-9 || math.Abs(stats.Profit-11) > 1e-9 {
		t.Fatalf("revenue/profit = %v/%v, want 20/11", stats.Revenue, stats.Profit)
	}
	if stats.ProjectCounts["completed"] != 1 {
		t.Fatalf("project counts = %+v", stats.ProjectCounts)
	}

	// Clone a completed project.
	cloneID, cloneName, err := svc.CloneProject(ctx, pid, CloneInput{BoardCount: 1})
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	if cloneName == "" || cloneID == pid {
		t.Fatalf("unexpected clone id/name: %d %q", cloneID, cloneName)
	}
	clone := mustDetail(t, svc, cloneID)
	if clone.Project.Status != "draft" {
		t.Fatalf("clone status = %s", clone.Project.Status)
	}
	if clone.Project.ParentProjectID == nil || *clone.Project.ParentProjectID != pid {
		t.Fatalf("clone parent = %v, want %d", clone.Project.ParentProjectID, pid)
	}
	if len(clone.Items) != 4 {
		t.Fatalf("clone items = %d, want 4", len(clone.Items))
	}
	for _, it := range clone.Items {
		if it.ComponentID == nil {
			t.Fatalf("clone lost component binding: %+v", it)
		}
	}

	// State guards: an in-progress project must reject BOM edits.
	pid2 := mustCreateProject(t, svc, "第二单", 1, &zero, 0)
	guarded := mustUpload(t, svc, pid2, "Name,Designator,Footprint,Quantity\n10k,R1,R0603,2\n")
	if guarded.Matched != 1 {
		t.Fatalf("guarded upload matched = %d", guarded.Matched)
	}
	detail2, err := svc.ConfirmProject(ctx, pid2)
	if err != nil {
		t.Fatalf("confirm second: %v", err)
	}
	itemID := detail2.Items[0].ID
	if got := findComponent(t, svc, "10k").Qty; got != 4 {
		t.Fatalf("10k stock after second confirm = %d, want 4", got)
	}

	_, err = svc.UploadBOM(ctx, pid2, "bom.csv", []byte(bomCSV))
	expectAPIError(t, err, 400, "草稿")
	expectAPIError(t, svc.BindItem(ctx, pid2, itemID, 0), 400, "草稿")
	expectAPIError(t, svc.DeleteItem(ctx, pid2, itemID), 400, "草稿")
	_, err = svc.CreateMissingComponents(ctx, pid2)
	expectAPIError(t, err, 400, "草稿")
	_, err = svc.RematchItems(ctx, pid2)
	expectAPIError(t, err, 400, "草稿")
	_, err = svc.NewComponentFromItem(ctx, pid2, itemID)
	expectAPIError(t, err, 400, "草稿")
	expectAPIError(t, svc.DeleteProject(ctx, pid2), 400, "草稿")

	if err := svc.CloseProject(ctx, pid2); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := svc.GetProjectDetail(ctx, pid2); err == nil {
		t.Fatal("closed project still exists")
	}
	if got := findComponent(t, svc, "10k").Qty; got != 6 {
		t.Fatalf("10k stock after close = %d, want 6", got)
	}
	logs, err := svc.ListLogs(ctx, compA, "return", 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	if logs.Total == 0 {
		t.Fatal("missing return stock log after close")
	}
}

func TestSettingsClearingPresetsPersists(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	settings, err := svc.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.FootprintPresets["电阻"]) != 9 {
		t.Fatalf("default resistor presets = %v", settings.FootprintPresets["电阻"])
	}

	err = svc.UpdateSettings(ctx, SettingsInput{
		DefaultLossRatio:  7,
		LowStockThreshold: 3,
		LocationPrefix:    map[string]string{"电阻": "RR"},
		SlotsPerBox:       10,
		SlotDigits:        3,
		FootprintPresets:  map[string][]string{"电阻": {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	settings, err = svc.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.FootprintPresets["电阻"]) != 0 {
		t.Fatalf("cleared resistor presets reverted to defaults: %v", settings.FootprintPresets["电阻"])
	}
	if len(settings.FootprintPresets["电容"]) == 0 {
		t.Fatal("other default presets were lost")
	}
	if settings.LocationPrefix["电阻"] != "RR" {
		t.Fatalf("prefix = %q", settings.LocationPrefix["电阻"])
	}
	if settings.DefaultLossRatio != 7 || settings.LowStockThreshold != 3 || settings.SlotsPerBox != 10 || settings.SlotDigits != 3 {
		t.Fatalf("settings not persisted: %+v", settings)
	}
	loc, err := svc.NextLocation(ctx, "电阻")
	if err != nil {
		t.Fatal(err)
	}
	if loc != "RR1-001" {
		t.Fatalf("next location = %q, want RR1-001", loc)
	}

	expectAPIError(t, svc.UpdateSettings(ctx, SettingsInput{SlotsPerBox: 0, SlotDigits: 2}), 400, "槽位")
	expectAPIError(t, svc.UpdateSettings(ctx, SettingsInput{SlotsPerBox: 8, SlotDigits: 5}), 400, "位数")
	expectAPIError(t, svc.UpdateSettings(ctx, SettingsInput{DefaultLossRatio: -1, SlotsPerBox: 8, SlotDigits: 2}), 400, "负数")
}

func TestComponentValidationDedupAndDeleteUnbind(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	id, err := svc.CreateComponent(ctx, ComponentInput{Name: "10K", Footprint: "0603", Category: "电阻", UnitPrice: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateComponent(ctx, ComponentInput{Name: "10k", Footprint: "0603", UnitPrice: 0.1})
	expectAPIError(t, err, 409, "已存在")

	expectAPIError(t, svc.UpdateComponent(ctx, id, ComponentInput{Name: " ", Footprint: "0603"}), 400, "名称")
	expectAPIError(t, svc.UpdateComponent(ctx, 9999, ComponentInput{Name: "x"}), 404, "不存在")

	if _, err := svc.AdjustStock(ctx, id, 3, "in"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.AdjustStock(ctx, id, -10, "out")
	expectAPIError(t, err, 400, "库存不足")
	_, err = svc.AdjustStock(ctx, id, 0, "")
	expectAPIError(t, err, 400, "不能为 0")

	pid := mustCreateProject(t, svc, "unbind", 1, nil, 0)
	if _, err := svc.UploadBOM(ctx, pid, "bom.csv", []byte("Name,Designator,Footprint,Quantity\n10k,R1,0603,1\n")); err != nil {
		t.Fatal(err)
	}
	unbound, err := svc.DeleteComponent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if unbound != 1 {
		t.Fatalf("unbound = %d, want 1", unbound)
	}
	detail := mustDetail(t, svc, pid)
	if detail.Items[0].ComponentID != nil || detail.Items[0].Component != nil {
		t.Fatalf("project item still bound: %+v", detail.Items[0])
	}
}

func TestRematchBindsNewlyCreatedComponent(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	pid := mustCreateProject(t, svc, "rematch", 1, nil, 0)
	if _, err := svc.UploadBOM(ctx, pid, "bom.csv", []byte("Name,Designator,Footprint,Quantity\n1N4148,D1,SOD-123,1\n")); err != nil {
		t.Fatal(err)
	}
	mustCreateComponent(t, svc, "1N4148", "SOD-123", "二极管", 0.1)
	res, err := svc.RematchItems(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched != 1 || res.Remaining != 0 {
		t.Fatalf("rematch = %+v, want matched 1 remaining 0", res)
	}
	detail := mustDetail(t, svc, pid)
	if detail.Items[0].ComponentID == nil {
		t.Fatal("rematch did not bind item")
	}
}

func TestPartialPurchaseShortageIsNotDoubleSubtracted(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	mustCreateComponent(t, svc, "1uF", "C0603", "电容", 1.0)
	zero := 0.0
	pid := mustCreateProject(t, svc, "partial", 1, &zero, 0)
	if _, err := svc.UploadBOM(ctx, pid, "bom.csv", []byte("Name,Designator,Footprint,Quantity\n1uF,C1,C0603,3\n")); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.ConfirmProject(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	item := detail.Items[0]
	if item.Needed != 3 || item.Occupied != 0 || item.Shortage != 3 {
		t.Fatalf("after confirm item = %+v", item)
	}

	detail, err = svc.PurchaseItems(ctx, pid, PurchaseInput{Items: []PurchaseItemInput{
		{ItemID: item.ID, Qty: 1, UnitPrice: 2.0},
	}})
	if err != nil {
		t.Fatal(err)
	}
	item = detail.Items[0]
	// shortage must be needed - occupied (2), not needed - occupied - bought (1).
	if item.Occupied != 1 || item.Bought != 1 || item.Shortage != 2 {
		t.Fatalf("partial purchase item = %+v, want occupied/bought/shortage 1/1/2", item)
	}
	if math.Abs(item.AllocatedCost-2.0) > 1e-9 {
		t.Fatalf("allocated = %v, want 2", item.AllocatedCost)
	}

	detail, err = svc.PurchaseItems(ctx, pid, PurchaseInput{Items: []PurchaseItemInput{
		{ItemID: item.ID, Qty: 5, UnitPrice: 2.0},
	}})
	if err != nil {
		t.Fatal(err)
	}
	item = detail.Items[0]
	if item.Occupied != 3 || item.Shortage != 0 {
		t.Fatalf("after over-purchase item = %+v", item)
	}
	// 2 for the cover of the first purchase + 2*2 for the remaining cover.
	if math.Abs(item.AllocatedCost-6.0) > 1e-9 {
		t.Fatalf("allocated = %v, want 6", item.AllocatedCost)
	}
	comp := findComponent(t, svc, "1uF")
	if comp.Qty != 3 || math.Abs(comp.UnitPrice-2.0) > 1e-9 {
		t.Fatalf("component = qty %d price %v, want 3/2", comp.Qty, comp.UnitPrice)
	}
}

func TestDraftProjectEstimatedShortagePreview(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	compSup := mustCreateComponent(t, svc, "AlphaSup", "FP-A", "其他", 0.5)
	compPart := mustCreateComponent(t, svc, "BetaPart", "FP-B", "其他", 0.25)
	compShare := mustCreateComponent(t, svc, "GammaShare", "FP-G", "其他", 1.0)
	compZero := mustCreateComponent(t, svc, "ZetaZero", "FP-Z", "其他", 0.1)
	for id, qty := range map[int64]int{compSup: 91, compPart: 4, compShare: 10} {
		if _, err := svc.AdjustStock(ctx, id, qty, "initial"); err != nil {
			t.Fatal(err)
		}
	}

	zero := 0.0
	pid := mustCreateProject(t, svc, "draft-preview", 1, &zero, 0)
	bomCSV := "Name,Designator,Footprint,Quantity\n" +
		"AlphaSup,DS1,FP-A,6\n" +
		"BetaPart,DP1,FP-B,10\n" +
		"GammaShare,DG1,FP-G,6\n" +
		"GammaShare,DG2,FP-G,6\n" +
		"OmegaUnbound,DU1,UNBOUND-FP,5\n"
	upload := mustUpload(t, svc, pid, bomCSV)
	if upload.Matched != 4 || upload.Total != 5 {
		t.Fatalf("upload = %+v, want matched 4 total 5", upload)
	}

	detail := mustDetail(t, svc, pid)
	checks := []struct {
		designator        string
		occupied          int
		estimatedOccupied int
		shortage          int
	}{
		{"DS1", 0, 6, 0},
		{"DP1", 0, 4, 6},
		{"DG1", 0, 6, 0},
		{"DG2", 0, 4, 2},
		{"DU1", 0, 0, 5},
	}
	preview := map[string]ProjectItem{}
	for _, want := range checks {
		it := findItem(t, detail, want.designator)
		if it.Occupied != want.occupied || it.EstimatedOccupied != want.estimatedOccupied || it.Shortage != want.shortage {
			t.Fatalf("draft item %s = occupied %d est %d shortage %d, want %d/%d/%d",
				want.designator, it.Occupied, it.EstimatedOccupied, it.Shortage,
				want.occupied, want.estimatedOccupied, want.shortage)
		}
		if it.AllocatedCost != 0 {
			t.Fatalf("draft item %s allocated_cost = %v, want 0", want.designator, it.AllocatedCost)
		}
		preview[want.designator] = *it
	}
	if detail.ShortageTotal != 13 {
		t.Fatalf("draft shortage_total = %d, want 13", detail.ShortageTotal)
	}
	if detail.CostComponents != 0 {
		t.Fatalf("draft cost_components = %v, want 0", detail.CostComponents)
	}

	shortages, err := svc.ListShortages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(shortages) != 0 {
		t.Fatalf("ListShortages returned %d rows for draft project, want 0", len(shortages))
	}

	unbound := findItem(t, detail, "DU1")
	if err := svc.BindItem(ctx, pid, unbound.ID, compZero); err != nil {
		t.Fatal(err)
	}
	confirmed, err := svc.ConfirmProject(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range checks {
		it := findItem(t, confirmed, want.designator)
		before := preview[want.designator]
		if it.Occupied != before.EstimatedOccupied || it.Shortage != before.Shortage {
			t.Fatalf("confirmed item %s occupied/shortage = %d/%d, want draft preview %d/%d",
				want.designator, it.Occupied, it.Shortage, before.EstimatedOccupied, before.Shortage)
		}
		if it.EstimatedOccupied != it.Occupied {
			t.Fatalf("confirmed item %s estimated_occupied = %d, want occupied %d",
				want.designator, it.EstimatedOccupied, it.Occupied)
		}
	}
}

func boolPtr(v bool) *bool { return &v }

func TestComponentNoLossAppliesToDraftAndConfirmedProjects(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	noLossID, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "FPC-24P", Footprint: "FPC-24", Category: "连接器", UnitPrice: 1.0, NoLoss: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdjustStock(ctx, noLossID, 10, "initial"); err != nil {
		t.Fatal(err)
	}
	normalID := mustCreateComponent(t, svc, "10k", "R0603", "电阻", 0.1)
	if _, err := svc.AdjustStock(ctx, normalID, 10, "initial"); err != nil {
		t.Fatal(err)
	}

	// LossRatio nil => use the default 5% global loss.
	pid := mustCreateProject(t, svc, "no-loss", 1, nil, 0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\nFPC-24P,FPC1,FPC-24,1\n10k,R1,R0603,1\n")

	draft := mustDetail(t, svc, pid)
	fpc := findItem(t, draft, "FPC1")
	if !fpc.NoLoss || fpc.Needed != 1 {
		t.Fatalf("draft no-loss item = no_loss %v needed %d, want true/1", fpc.NoLoss, fpc.Needed)
	}
	if fpc.Component == nil || !fpc.Component.NoLoss {
		t.Fatalf("draft component brief no_loss = %+v, want true", fpc.Component)
	}
	res := findItem(t, draft, "R1")
	if res.NoLoss || res.Needed != 2 {
		t.Fatalf("draft normal item = no_loss %v needed %d, want false/2", res.NoLoss, res.Needed)
	}
	if fpc.InferredCategory == "" {
		t.Fatalf("draft item inferred_category is empty")
	}

	confirmed, err := svc.ConfirmProject(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	fpc = findItem(t, confirmed, "FPC1")
	if !fpc.NoLoss || fpc.Needed != 1 || fpc.Occupied != 1 {
		t.Fatalf("confirmed no-loss item = no_loss %v needed %d occupied %d, want true/1/1", fpc.NoLoss, fpc.Needed, fpc.Occupied)
	}
	res = findItem(t, confirmed, "R1")
	if res.NoLoss || res.Needed != 2 || res.Occupied != 2 {
		t.Fatalf("confirmed normal item = no_loss %v needed %d occupied %d, want false/2/2", res.NoLoss, res.Needed, res.Occupied)
	}
}

func TestSetItemLossOverridesComponentDefaultInDraft(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	mustCreateComponent(t, svc, "Header", "H2.0", "电阻", 0.5) // 电阻 incurs loss by default
	noLossID, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "Shield", Footprint: "SMD", Category: "其他", UnitPrice: 0.2, NoLoss: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if noLossID == 0 {
		t.Fatal("missing component id")
	}
	pid := mustCreateProject(t, svc, "override", 1, nil, 0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\nHeader,J1,H2.0,1\nShield,SH1,SMD,1\n")

	before := mustDetail(t, svc, pid)
	header := findItem(t, before, "J1")
	shield := findItem(t, before, "SH1")
	if header.NoLoss || header.Needed != 2 {
		t.Fatalf("header before override = no_loss %v needed %d, want false/2", header.NoLoss, header.Needed)
	}
	if !shield.NoLoss || shield.Needed != 1 {
		t.Fatalf("shield before override = no_loss %v needed %d, want true/1", shield.NoLoss, shield.Needed)
	}

	after, err := svc.SetItemLoss(ctx, pid, header.ID, boolPtr(true))
	if err != nil {
		t.Fatalf("enable no_loss: %v", err)
	}
	header = findItem(t, after, "J1")
	if !header.NoLoss || header.Needed != 1 {
		t.Fatalf("header after no_loss=true = no_loss %v needed %d, want true/1", header.NoLoss, header.Needed)
	}

	after, err = svc.SetItemLoss(ctx, pid, shield.ID, boolPtr(false))
	if err != nil {
		t.Fatalf("disable no_loss: %v", err)
	}
	shield = findItem(t, after, "SH1")
	if shield.NoLoss || shield.Needed != 2 {
		t.Fatalf("shield after no_loss=false = no_loss %v needed %d, want false/2", shield.NoLoss, shield.Needed)
	}

	// Clearing the override inherits the component default again.
	after, err = svc.SetItemLoss(ctx, pid, shield.ID, nil)
	if err != nil {
		t.Fatalf("clear override: %v", err)
	}
	shield = findItem(t, after, "SH1")
	if !shield.NoLoss || shield.Needed != 1 {
		t.Fatalf("shield after clear override = no_loss %v needed %d, want true/1", shield.NoLoss, shield.Needed)
	}

	if _, err := svc.ConfirmProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	_, err = svc.SetItemLoss(ctx, pid, header.ID, boolPtr(false))
	expectAPIError(t, err, 400, "草稿")
}

func TestConfirmFreezesItemNoLossAgainstComponentChanges(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	compID := mustCreateComponent(t, svc, "Relay", "DIP-8", "电阻", 1.0)
	if _, err := svc.AdjustStock(ctx, compID, 20, "initial"); err != nil {
		t.Fatal(err)
	}
	pid := mustCreateProject(t, svc, "freeze", 1, nil, 0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\nRelay,K1,DIP-8,1\n")
	confirmed, err := svc.ConfirmProject(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	item := findItem(t, confirmed, "K1")
	if item.NoLoss || item.Needed != 2 {
		t.Fatalf("confirmed before toggle = no_loss %v needed %d, want false/2", item.NoLoss, item.Needed)
	}
	if _, err := svc.CompleteProject(ctx, pid); err != nil {
		t.Fatal(err)
	}

	comp := findComponent(t, svc, "Relay")
	if err := svc.UpdateComponent(ctx, comp.ID, ComponentInput{
		Name: comp.Name, Footprint: comp.Footprint, Category: comp.Category,
		Aliases: comp.AliasList, UnitPrice: comp.UnitPrice, Note: comp.Note,
		Location: comp.Location, Threshold: comp.Threshold, NoLoss: true,
	}); err != nil {
		t.Fatal(err)
	}
	after := mustDetail(t, svc, pid)
	item = findItem(t, after, "K1")
	if item.NoLoss || item.Needed != 2 {
		t.Fatalf("completed item altered after component toggle = no_loss %v needed %d, want false/2", item.NoLoss, item.Needed)
	}
	if item.Component == nil || !item.Component.NoLoss {
		t.Fatalf("component brief should reflect current component no_loss true: %+v", item.Component)
	}

	// A new draft cloned from the completed project keeps the frozen item flag.
	cloneID, _, err := svc.CloneProject(ctx, pid, CloneInput{BoardCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	cloned := mustDetail(t, svc, cloneID)
	cloneItem := findItem(t, cloned, "K1")
	if cloneItem.NoLoss || cloneItem.Needed != 2 {
		t.Fatalf("cloned item = no_loss %v needed %d, want preserved false/2", cloneItem.NoLoss, cloneItem.Needed)
	}
}

func TestClonePreservesItemNoLossOverrides(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	compA, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "CompA", Footprint: "FP-A", Category: "其他", UnitPrice: 0.5, NoLoss: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdjustStock(ctx, compA, 20, "initial"); err != nil {
		t.Fatal(err)
	}
	compB := mustCreateComponent(t, svc, "CompB", "FP-B", "其他", 0.5)
	if _, err := svc.AdjustStock(ctx, compB, 20, "initial"); err != nil {
		t.Fatal(err)
	}
	pid := mustCreateProject(t, svc, "clone-overrides", 1, nil, 0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\nCompA,A1,FP-A,1\nCompB,B1,FP-B,1\n")
	draft := mustDetail(t, svc, pid)
	a := findItem(t, draft, "A1")
	b := findItem(t, draft, "B1")
	if _, err := svc.SetItemLoss(ctx, pid, a.ID, boolPtr(false)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetItemLoss(ctx, pid, b.ID, boolPtr(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteProject(ctx, pid); err != nil {
		t.Fatal(err)
	}

	cloneID, _, err := svc.CloneProject(ctx, pid, CloneInput{BoardCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	cloned := mustDetail(t, svc, cloneID)
	cloneA := findItem(t, cloned, "A1")
	cloneB := findItem(t, cloned, "B1")
	if cloneA.NoLoss || cloneA.Needed != 2 {
		t.Fatalf("clone item A = no_loss %v needed %d, want false/2", cloneA.NoLoss, cloneA.Needed)
	}
	if !cloneB.NoLoss || cloneB.Needed != 1 {
		t.Fatalf("clone item B = no_loss %v needed %d, want true/1", cloneB.NoLoss, cloneB.Needed)
	}
}

func TestCreateComponentForItemUsesExplicitFieldsAndResetsOverride(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	pid := mustCreateProject(t, svc, "modal-create", 1, nil, 0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\nSTM32,U1,LQFP-48,1\n")
	draft := mustDetail(t, svc, pid)
	item := findItem(t, draft, "U1")
	if _, err := svc.SetItemLoss(ctx, pid, item.ID, boolPtr(true)); err != nil {
		t.Fatal(err)
	}
	var rawOverride sql.NullInt64
	if err := svc.sql.QueryRowContext(ctx, `SELECT no_loss FROM project_items WHERE id=?`, item.ID).Scan(&rawOverride); err != nil {
		t.Fatal(err)
	}
	if !rawOverride.Valid || rawOverride.Int64 != 1 {
		t.Fatalf("override before create = %+v, want 1", rawOverride)
	}

	input := ComponentInput{
		Name:      "Custom STM32",
		Footprint: "LQFP-48",
		Category:  "IC",
		Aliases:   []string{"MCU"},
		UnitPrice: 12.5,
		Note:      "modal note",
		Location:  "",
		Threshold: nil,
		NoLoss:    true,
	}
	result, err := svc.CreateComponentForItem(ctx, pid, item.ID, input)
	if err != nil {
		t.Fatalf("CreateComponentForItem: %v", err)
	}
	if result.ComponentID == 0 || result.Category != "IC" || result.Location != "" {
		t.Fatalf("result = %+v, want category IC and empty location", result)
	}

	list, err := svc.ListComponents(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var created *Component
	for i := range list {
		if list[i].ID == result.ComponentID {
			created = &list[i]
			break
		}
	}
	if created == nil {
		t.Fatal("created component not found")
	}
	if created.Name != input.Name || created.Footprint != input.Footprint || created.Category != "IC" ||
		created.UnitPrice != input.UnitPrice || created.Note != input.Note || created.Location != "" ||
		!created.NoLoss || created.Threshold != nil || len(created.AliasList) != 1 || created.AliasList[0] != "MCU" {
		t.Fatalf("created component fields = %+v", created)
	}

	if err := svc.sql.QueryRowContext(ctx, `SELECT no_loss FROM project_items WHERE id=?`, item.ID).Scan(&rawOverride); err != nil {
		t.Fatal(err)
	}
	if rawOverride.Valid {
		t.Fatalf("item override after create = %+v, want NULL (inherit)", rawOverride)
	}
	detail := mustDetail(t, svc, pid)
	bound := findItem(t, detail, "U1")
	if bound.ComponentID == nil || *bound.ComponentID != result.ComponentID {
		t.Fatalf("item component_id = %v, want %d", bound.ComponentID, result.ComponentID)
	}
	if !bound.NoLoss || bound.Needed != 1 {
		t.Fatalf("bound item = no_loss %v needed %d, want true/1 inherited", bound.NoLoss, bound.Needed)
	}

	_, err = svc.CreateComponentForItem(ctx, pid, item.ID, ComponentInput{
		Name: "custom stm32", Footprint: "LQFP-48", Category: "IC",
	})
	expectAPIError(t, err, 409, "已存在")
}

func lossFloatPtr(v float64) *float64 { return &v }

func TestLossPolicyPrecedenceAndCategorySettings(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	settings, err := svc.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(settings.LossCategories, ",") != "电阻,电容,LED" {
		t.Fatalf("default loss_categories = %v, want 电阻,电容,LED", settings.LossCategories)
	}

	mustCreateComponent(t, svc, "10k", "R0603", "电阻", 0.5)
	mustCreateComponent(t, svc, "LM358", "SOP-8", "IC", 1.0)
	if _, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "0.1uF", Footprint: "C0603", Category: "电容", UnitPrice: 0.2, LossMode: "disabled",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "FPC-24P", Footprint: "FPC-24", Category: "连接器", UnitPrice: 1.0, LossMode: "enabled",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "LegacyFlag", Footprint: "FP-L", Category: "其他", UnitPrice: 0.1, NoLoss: true,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateComponent(ctx, ComponentInput{Name: "BadMode", LossMode: "bogus"})
	expectAPIError(t, err, 400, "无效的损耗策略")

	res := findComponent(t, svc, "10k")
	if res.LossMode != "default" || res.NoLoss {
		t.Fatalf("10k policy = mode %q no_loss %v, want default/false", res.LossMode, res.NoLoss)
	}
	ic := findComponent(t, svc, "LM358")
	if ic.LossMode != "default" || !ic.NoLoss {
		t.Fatalf("LM358 policy = mode %q no_loss %v, want default/true", ic.LossMode, ic.NoLoss)
	}
	capDisabled := findComponent(t, svc, "0.1uF")
	if capDisabled.LossMode != "disabled" || !capDisabled.NoLoss {
		t.Fatalf("0.1uF policy = mode %q no_loss %v, want disabled/true", capDisabled.LossMode, capDisabled.NoLoss)
	}
	connEnabled := findComponent(t, svc, "FPC-24P")
	if connEnabled.LossMode != "enabled" || connEnabled.NoLoss {
		t.Fatalf("FPC policy = mode %q no_loss %v, want enabled/false", connEnabled.LossMode, connEnabled.NoLoss)
	}
	legacy := findComponent(t, svc, "LegacyFlag")
	if legacy.LossMode != "disabled" || !legacy.NoLoss {
		t.Fatalf("legacy no_loss policy = mode %q no_loss %v, want disabled/true", legacy.LossMode, legacy.NoLoss)
	}

	// Empty loss_categories must be preserved rather than reset to defaults.
	baseSettings := SettingsInput{
		DefaultLossRatio:  5,
		LowStockThreshold: 0,
		LocationPrefix:    map[string]string{},
		SlotsPerBox:       8,
		SlotDigits:        2,
		FootprintPresets:  map[string][]string{},
	}
	withEmpty := baseSettings
	withEmpty.LossCategories = []string{}
	if err := svc.UpdateSettings(ctx, withEmpty); err != nil {
		t.Fatal(err)
	}
	settings, err = svc.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.LossCategories == nil || len(settings.LossCategories) != 0 {
		t.Fatalf("empty loss_categories = %#v, want empty non-nil slice", settings.LossCategories)
	}
	if res = findComponent(t, svc, "10k"); !res.NoLoss {
		t.Fatalf("10k with empty loss categories should be no-loss: %+v", res)
	}
	if connEnabled = findComponent(t, svc, "FPC-24P"); connEnabled.NoLoss {
		t.Fatalf("explicit enabled should still incur loss with empty categories: %+v", connEnabled)
	}
	// Omitting loss_categories in a later update preserves the stored empty list.
	if err := svc.UpdateSettings(ctx, baseSettings); err != nil {
		t.Fatal(err)
	}
	settings, err = svc.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.LossCategories == nil || len(settings.LossCategories) != 0 {
		t.Fatalf("omitted loss_categories reset stored value to %#v", settings.LossCategories)
	}

	// Deduplicate and trim categories.
	withCats := baseSettings
	withCats.LossCategories = []string{" 电阻 ", "电阻", "LED", ""}
	if err := svc.UpdateSettings(ctx, withCats); err != nil {
		t.Fatal(err)
	}
	settings, err = svc.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(settings.LossCategories, ",") != "电阻,LED" {
		t.Fatalf("normalized loss_categories = %v, want 电阻,LED", settings.LossCategories)
	}

	// Draft/BOM precedence: BOM override > component mode > category setting.
	resID := res.ID
	if _, err := svc.AdjustStock(ctx, resID, 100, "init"); err != nil {
		t.Fatal(err)
	}
	icID := ic.ID
	if _, err := svc.AdjustStock(ctx, icID, 100, "init"); err != nil {
		t.Fatal(err)
	}
	pid := mustCreateProject(t, svc, "policy", 1, nil, 0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\n10k,R1,R0603,1\nLM358,U1,SOP-8,1\n")
	detail := mustDetail(t, svc, pid)
	resItem := findItem(t, detail, "R1")
	if resItem.NoLoss || resItem.Needed != 2 {
		t.Fatalf("res draft item = no_loss %v needed %d, want false/2", resItem.NoLoss, resItem.Needed)
	}
	icItem := findItem(t, detail, "U1")
	if !icItem.NoLoss || icItem.Needed != 1 {
		t.Fatalf("ic draft item = no_loss %v needed %d, want true/1", icItem.NoLoss, icItem.Needed)
	}

	// Component mode=disabled wins over category loss and turns off loss.
	resComp := findComponent(t, svc, "10k")
	if err := svc.UpdateComponent(ctx, resComp.ID, ComponentInput{
		Name: resComp.Name, Footprint: resComp.Footprint, Category: resComp.Category,
		Aliases: resComp.AliasList, UnitPrice: resComp.UnitPrice, Note: resComp.Note,
		Location: resComp.Location, Threshold: resComp.Threshold, LossMode: "disabled",
	}); err != nil {
		t.Fatal(err)
	}
	detail = mustDetail(t, svc, pid)
	resItem = findItem(t, detail, "R1")
	if !resItem.NoLoss || resItem.Needed != 1 {
		t.Fatalf("res item after component disabled = no_loss %v needed %d, want true/1", resItem.NoLoss, resItem.Needed)
	}
	if resItem.Component == nil || resItem.Component.LossMode != "disabled" || !resItem.Component.NoLoss {
		t.Fatalf("res component brief = %+v", resItem.Component)
	}

	// BOM override false wins over component disabled.
	detail, err = svc.SetItemLoss(ctx, pid, resItem.ID, boolPtr(false))
	if err != nil {
		t.Fatal(err)
	}
	resItem = findItem(t, detail, "R1")
	if resItem.NoLoss || resItem.Needed != 2 {
		t.Fatalf("res item after BOM false override = no_loss %v needed %d, want false/2", resItem.NoLoss, resItem.Needed)
	}

	// Component mode=enabled wins over category not in loss list.
	icComp := findComponent(t, svc, "LM358")
	if err := svc.UpdateComponent(ctx, icComp.ID, ComponentInput{
		Name: icComp.Name, Footprint: icComp.Footprint, Category: icComp.Category,
		Aliases: icComp.AliasList, UnitPrice: icComp.UnitPrice, Note: icComp.Note,
		Location: icComp.Location, Threshold: icComp.Threshold, LossMode: "enabled",
	}); err != nil {
		t.Fatal(err)
	}
	detail = mustDetail(t, svc, pid)
	icItem = findItem(t, detail, "U1")
	if icItem.NoLoss || icItem.Needed != 2 {
		t.Fatalf("ic item after component enabled = no_loss %v needed %d, want false/2", icItem.NoLoss, icItem.Needed)
	}

	// BOM override true wins over component enabled.
	detail, err = svc.SetItemLoss(ctx, pid, icItem.ID, boolPtr(true))
	if err != nil {
		t.Fatal(err)
	}
	icItem = findItem(t, detail, "U1")
	if !icItem.NoLoss || icItem.Needed != 1 {
		t.Fatalf("ic item after BOM true override = no_loss %v needed %d, want true/1", icItem.NoLoss, icItem.Needed)
	}

	// Clearing overrides returns to component policy.
	detail, err = svc.SetItemLoss(ctx, pid, resItem.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	detail, err = svc.SetItemLoss(ctx, pid, icItem.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	resItem = findItem(t, detail, "R1")
	icItem = findItem(t, detail, "U1")
	if !resItem.NoLoss || resItem.Needed != 1 {
		t.Fatalf("res item after clearing override = no_loss %v needed %d, want true/1", resItem.NoLoss, resItem.Needed)
	}
	if icItem.NoLoss || icItem.Needed != 2 {
		t.Fatalf("ic item after clearing override = no_loss %v needed %d, want false/2", icItem.NoLoss, icItem.Needed)
	}
}

func TestProjectExtraLossesStockAndCost(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	compID := mustCreateComponent(t, svc, "10k", "R0603", "电阻", 0.5)
	if _, err := svc.AdjustStock(ctx, compID, 20, "initial"); err != nil {
		t.Fatal(err)
	}
	zero := 0.0
	pid := mustCreateProject(t, svc, "loss-cost", 2, &zero, 1.0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\n10k,R1,R0603,1\n")
	if _, err := svc.ConfirmProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 18 {
		t.Fatalf("stock after confirm = %d, want 18", got)
	}

	detail, err := svc.AddProjectLoss(ctx, pid, ProjectLossInput{
		ComponentID: &compID, Qty: 3, DeductStock: true, Note: "破损",
	})
	if err != nil {
		t.Fatalf("add stock loss: %v", err)
	}
	if len(detail.Losses) != 1 {
		t.Fatalf("losses = %+v, want 1", detail.Losses)
	}
	loss := detail.Losses[0]
	if loss.ComponentID == nil || *loss.ComponentID != compID || loss.Name != "10k" || loss.Footprint != "R0603" ||
		loss.Qty != 3 || loss.UnitPrice != 0.5 || loss.Cost != 1.5 || !loss.DeductStock || loss.Note != "破损" {
		t.Fatalf("loss record = %+v", loss)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 15 {
		t.Fatalf("stock after loss = %d, want 15", got)
	}
	logs, err := svc.ListLogs(ctx, compID, "loss", 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	if logs.Total != 1 || logs.Items[0].Delta != -3 || logs.Items[0].Note != "项目额外损耗：破损" ||
		logs.Items[0].ProjectID == nil || *logs.Items[0].ProjectID != pid {
		t.Fatalf("loss logs = %+v", logs)
	}
	if detail.CostComponents != 1.0 || detail.CostLosses != 1.5 || detail.CostExtra != 1.0 ||
		detail.CostTotal != 3.5 || detail.CostPerBoard != 1.75 {
		t.Fatalf("detail costs = components %v losses %v extra %v total %v perBoard %v",
			detail.CostComponents, detail.CostLosses, detail.CostExtra, detail.CostTotal, detail.CostPerBoard)
	}
	if detail.EstimatedCostComponents != 1.0 || detail.EstimatedCostTotal != 3.5 || detail.EstimatedCostPerBoard != 1.75 {
		t.Fatalf("detail estimated = comp %v total %v perBoard %v",
			detail.EstimatedCostComponents, detail.EstimatedCostTotal, detail.EstimatedCostPerBoard)
	}
	if detail.Project.LossCost != 1.5 || detail.Project.CostTotal != 3.5 || detail.Project.CostPerBoard != 1.75 ||
		detail.Project.EstimatedCostTotal != 3.5 || detail.Project.EstimatedCostPerBoard != 1.75 {
		t.Fatalf("project costs = %+v", detail.Project)
	}
	if detail.Items[0].EstimatedCost != 1.0 {
		t.Fatalf("in-progress item estimated_cost = %v, want 1.0", detail.Items[0].EstimatedCost)
	}
	member := detail.Series.Members[0]
	if member.CostTotal != 3.5 || member.CostPerBoard != 1.75 {
		t.Fatalf("series member = %+v, want cost 3.5 perBoard 1.75", member)
	}

	projects, err := svc.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var listed *Project
	for i := range projects {
		if projects[i].ID == pid {
			listed = &projects[i]
			break
		}
	}
	if listed == nil {
		t.Fatal("project missing from ListProjects")
	}
	if listed.LossCost != 1.5 || listed.CostTotal != 3.5 || listed.CostPerBoard != 1.75 ||
		listed.EstimatedCostTotal != 3.5 || listed.EstimatedCostPerBoard != 1.75 {
		t.Fatalf("ListProjects cost = %+v", *listed)
	}

	stats, err := svc.StatsOverview(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if stats.CostActive != 3.5 || stats.CostCompleted != 0 || stats.Consumed != 0 {
		t.Fatalf("in-progress stats = active %v completed %v consumed %d", stats.CostActive, stats.CostCompleted, stats.Consumed)
	}

	if _, err := svc.CompleteProject(ctx, pid); err != nil {
		t.Fatal(err)
	}
	stats, err = svc.StatsOverview(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if stats.CostCompleted != 3.5 || stats.CostActive != 3.5 || stats.Consumed != 5 {
		t.Fatalf("completed stats = active %v completed %v consumed %d, want 3.5/3.5/5",
			stats.CostActive, stats.CostCompleted, stats.Consumed)
	}
	if len(stats.Trend) != 1 || stats.Trend[0].Cost != 3.5 {
		t.Fatalf("monthly trend = %+v, want cost 3.5", stats.Trend)
	}

	// Custom non-stock loss on a completed project ignores deduct_stock.
	detail, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{
		Name: " 返工费 ", Qty: 2, UnitPrice: lossFloatPtr(1.25), DeductStock: true,
	})
	if err != nil {
		t.Fatalf("add custom loss: %v", err)
	}
	if len(detail.Losses) != 2 {
		t.Fatalf("losses after custom = %+v", detail.Losses)
	}
	custom := detail.Losses[1]
	if custom.ComponentID != nil || custom.Name != "返工费" || custom.Qty != 2 || custom.UnitPrice != 1.25 ||
		custom.Cost != 2.5 || custom.DeductStock {
		t.Fatalf("custom loss = %+v", custom)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 15 {
		t.Fatalf("stock after custom loss = %d, want 15", got)
	}
	if detail.CostLosses != 4.0 || detail.CostTotal != 6.0 || detail.CostPerBoard != 3.0 {
		t.Fatalf("costs after custom = losses %v total %v perBoard %v",
			detail.CostLosses, detail.CostTotal, detail.CostPerBoard)
	}
	stats, err = svc.StatsOverview(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if stats.CostCompleted != 6.0 || stats.Consumed != 5 {
		t.Fatalf("stats after custom = completed %v consumed %d, want 6/5", stats.CostCompleted, stats.Consumed)
	}

	// Deleting the custom loss removes cost without touching stock.
	customID := custom.ID
	detail, err = svc.DeleteProjectLoss(ctx, pid, customID)
	if err != nil {
		t.Fatalf("delete custom loss: %v", err)
	}
	if len(detail.Losses) != 1 || detail.CostLosses != 1.5 || detail.CostTotal != 3.5 {
		t.Fatalf("after deleting custom loss = %+v losses=%v total=%v", detail.Losses, detail.CostLosses, detail.CostTotal)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 15 {
		t.Fatalf("stock after deleting custom loss = %d, want 15", got)
	}

	// Deleting the stock-backed loss returns stock and logs a return entry.
	stockLossID := detail.Losses[0].ID
	detail, err = svc.DeleteProjectLoss(ctx, pid, stockLossID)
	if err != nil {
		t.Fatalf("delete stock loss: %v", err)
	}
	if len(detail.Losses) != 0 || detail.CostLosses != 0 || detail.CostTotal != 2.0 {
		t.Fatalf("after deleting stock loss = losses %v total %v", detail.Losses, detail.CostTotal)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 18 {
		t.Fatalf("stock after deleting stock loss = %d, want 18", got)
	}
	returnLogs, err := svc.ListLogs(ctx, compID, "return", 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	if returnLogs.Total != 1 || returnLogs.Items[0].Delta != 3 || returnLogs.Items[0].Note != "撤销额外损耗退回" {
		t.Fatalf("return logs = %+v", returnLogs)
	}
	stats, err = svc.StatsOverview(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if stats.CostCompleted != 2.0 || stats.Consumed != 2 {
		t.Fatalf("stats after deletes = completed %v consumed %d, want 2/2", stats.CostCompleted, stats.Consumed)
	}
}

func TestProjectExtraLossValidationAndLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	compID := mustCreateComponent(t, svc, "10k", "R0603", "电阻", 0.5)
	if _, err := svc.AdjustStock(ctx, compID, 10, "initial"); err != nil {
		t.Fatal(err)
	}

	draftID := mustCreateProject(t, svc, "draft-loss", 1, nil, 0)
	_, err := svc.AddProjectLoss(ctx, draftID, ProjectLossInput{Name: "draft", Qty: 1, UnitPrice: lossFloatPtr(1)})
	expectAPIError(t, err, 400, "草稿")

	zero := 0.0
	pid := mustCreateProject(t, svc, "loss-validation", 1, &zero, 0)
	mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\n10k,R1,R0603,1\n")
	if _, err := svc.ConfirmProject(ctx, pid); err != nil {
		t.Fatal(err)
	}

	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{ComponentID: &compID, Qty: 0, DeductStock: true})
	expectAPIError(t, err, 400, "数量需要为正数")
	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{ComponentID: &compID, Qty: 1, Cost: lossFloatPtr(-1)})
	expectAPIError(t, err, 400, "费用不能为负数")
	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{ComponentID: &compID, Qty: 1, UnitPrice: lossFloatPtr(-1)})
	expectAPIError(t, err, 400, "单价不能为负数")
	missing := int64(99999)
	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{ComponentID: &missing, Qty: 1})
	expectAPIError(t, err, 404, "元件不存在")
	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{Qty: 1, UnitPrice: lossFloatPtr(1)})
	expectAPIError(t, err, 400, "损耗名称不能为空")
	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{Name: "x", Qty: 1, Cost: lossFloatPtr(-1)})
	expectAPIError(t, err, 400, "费用不能为负数")
	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{Name: "x", Qty: 1, UnitPrice: lossFloatPtr(-1)})
	expectAPIError(t, err, 400, "单价不能为负数")

	// Insufficient stock is rejected with the helpful message.
	_, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{ComponentID: &compID, Qty: 100, DeductStock: true})
	expectAPIError(t, err, 400, "库存不足")
	expectAPIError(t, err, 400, "当前仅 9")
	expectAPIError(t, err, 400, "可取消勾选「扣减库存」")

	// Same quantity with deduct_stock=false is allowed and records cost only.
	detail, err := svc.AddProjectLoss(ctx, pid, ProjectLossInput{
		ComponentID: &compID, Qty: 100, Cost: lossFloatPtr(20), DeductStock: false,
	})
	if err != nil {
		t.Fatalf("deduct_stock=false loss: %v", err)
	}
	if len(detail.Losses) != 1 || detail.Losses[0].DeductStock || detail.Losses[0].Cost != 20 ||
		detail.Losses[0].UnitPrice != 0.2 {
		t.Fatalf("non-deduct loss = %+v", detail.Losses)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 9 {
		t.Fatalf("stock after non-deduct loss = %d, want 9", got)
	}
	if logs, err := svc.ListLogs(ctx, compID, "loss", 200, 0); err != nil || logs.Total != 0 {
		t.Fatalf("unexpected loss logs for non-deduct loss: %+v err %v", logs, err)
	}
	if _, err := svc.DeleteProjectLoss(ctx, pid, detail.Losses[0].ID); err != nil {
		t.Fatal(err)
	}

	// Cost-only component loss deducts stock and computes unit price.
	detail, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{
		ComponentID: &compID, Qty: 2, Cost: lossFloatPtr(3), DeductStock: true,
	})
	if err != nil {
		t.Fatalf("cost-only stock loss: %v", err)
	}
	if detail.Losses[0].Cost != 3 || detail.Losses[0].UnitPrice != 1.5 {
		t.Fatalf("cost-only loss = %+v", detail.Losses[0])
	}
	if got := findComponent(t, svc, "10k").Qty; got != 7 {
		t.Fatalf("stock after cost-only loss = %d, want 7", got)
	}
	detail, err = svc.DeleteProjectLoss(ctx, pid, detail.Losses[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 9 {
		t.Fatalf("stock after deleting stock-backed loss = %d, want 9", got)
	}
	_, err = svc.DeleteProjectLoss(ctx, pid, 99999)
	expectAPIError(t, err, 404, "额外损耗记录不存在")

	// CloseProject returns both occupied BOM stock and stock-backed loss stock.
	detail, err = svc.AddProjectLoss(ctx, pid, ProjectLossInput{ComponentID: &compID, Qty: 2, DeductStock: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 7 {
		t.Fatalf("stock before close = %d, want 7", got)
	}
	if err := svc.CloseProject(ctx, pid); err != nil {
		t.Fatalf("close project: %v", err)
	}
	if got := findComponent(t, svc, "10k").Qty; got != 10 {
		t.Fatalf("stock after close = %d, want 10", got)
	}
	returnLogs, err := svc.ListLogs(ctx, compID, "return", 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	notes := map[string]bool{}
	for _, l := range returnLogs.Items {
		notes[l.Note] = true
	}
	if !notes["撤销额外损耗退回"] || !notes["项目关闭退回"] || !notes["项目关闭退回额外损耗"] {
		t.Fatalf("return log notes = %v", notes)
	}

	// CloneProject must not copy project_losses.
	pid2 := mustCreateProject(t, svc, "loss-clone", 1, &zero, 0)
	mustUpload(t, svc, pid2, "Name,Designator,Footprint,Quantity\n10k,R1,R0603,1\n")
	if _, err := svc.ConfirmProject(ctx, pid2); err != nil {
		t.Fatal(err)
	}
	detail, err = svc.AddProjectLoss(ctx, pid2, ProjectLossInput{Name: "clone-fee", Qty: 1, UnitPrice: lossFloatPtr(2)})
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Losses) != 1 || detail.CostLosses != 2 {
		t.Fatalf("pid2 losses = %+v cost %v", detail.Losses, detail.CostLosses)
	}
	if _, err := svc.CompleteProject(ctx, pid2); err != nil {
		t.Fatal(err)
	}
	cloneID, _, err := svc.CloneProject(ctx, pid2, CloneInput{BoardCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	cloned := mustDetail(t, svc, cloneID)
	if len(cloned.Losses) != 0 || cloned.CostLosses != 0 {
		t.Fatalf("cloned project copied losses: %+v cost %v", cloned.Losses, cloned.CostLosses)
	}
	original := mustDetail(t, svc, pid2)
	if len(original.Losses) != 1 || original.CostLosses != 2 {
		t.Fatalf("original losses changed by clone: %+v", original.Losses)
	}

	// DeleteComponent nullifies project_losses.component_id without deleting cost.
	detail, err = svc.AddProjectLoss(ctx, pid2, ProjectLossInput{ComponentID: &compID, Qty: 1, DeductStock: false})
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Losses) != 2 || detail.CostLosses != 2.5 {
		t.Fatalf("losses before delete component = %+v cost %v", detail.Losses, detail.CostLosses)
	}
	if _, err := svc.DeleteComponent(ctx, compID); err != nil {
		t.Fatal(err)
	}
	afterDelete := mustDetail(t, svc, pid2)
	if len(afterDelete.Losses) != 2 || afterDelete.CostLosses != 2.5 {
		t.Fatalf("losses after delete component = %+v cost %v, want preserved 2/2.5",
			afterDelete.Losses, afterDelete.CostLosses)
	}
	var compLoss *ProjectLoss
	for i := range afterDelete.Losses {
		if afterDelete.Losses[i].Name == "10k" {
			compLoss = &afterDelete.Losses[i]
		}
	}
	if compLoss == nil || compLoss.ComponentID != nil || compLoss.Cost != 0.5 {
		t.Fatalf("component loss after delete component = %+v, want component_id nil cost 0.5", compLoss)
	}
}

func TestDraftEstimatedCostAndPerBoardCost(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	resID := mustCreateComponent(t, svc, "10k", "R0603", "电阻", 0.5)
	icID := mustCreateComponent(t, svc, "LM358", "SOP-8", "IC", 2.0)
	for _, id := range []int64{resID, icID} {
		if _, err := svc.AdjustStock(ctx, id, 100, "init"); err != nil {
			t.Fatal(err)
		}
	}
	pid := mustCreateProject(t, svc, "draft-estimate", 4, nil, 1.0)
	upload := mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\n10k,R1,R0603,2\nLM358,U1,SOP-8,1\n0.1u,C1,C0603,1\n")
	if upload.Matched != 2 || upload.Total != 3 {
		t.Fatalf("upload = %+v, want matched 2 total 3", upload)
	}
	detail := mustDetail(t, svc, pid)

	resItem := findItem(t, detail, "R1")
	if resItem.NoLoss || resItem.Needed != 9 || resItem.EstimatedCost != 4.5 {
		t.Fatalf("10k draft item = no_loss %v needed %d est %v, want false/9/4.5",
			resItem.NoLoss, resItem.Needed, resItem.EstimatedCost)
	}
	icItem := findItem(t, detail, "U1")
	if !icItem.NoLoss || icItem.Needed != 4 || icItem.EstimatedCost != 8.0 {
		t.Fatalf("LM358 draft item = no_loss %v needed %d est %v, want true/4/8",
			icItem.NoLoss, icItem.Needed, icItem.EstimatedCost)
	}
	unbound := findItem(t, detail, "C1")
	if unbound.InferredCategory != "电容" || unbound.NoLoss || unbound.Needed != 5 || unbound.EstimatedCost != 0 {
		t.Fatalf("unbound draft item = inferred %q no_loss %v needed %d est %v, want 电容/false/5/0",
			unbound.InferredCategory, unbound.NoLoss, unbound.Needed, unbound.EstimatedCost)
	}
	if detail.CostComponents != 0 || detail.CostLosses != 0 || detail.CostExtra != 1.0 ||
		detail.CostTotal != 1.0 || detail.CostPerBoard != 0.25 {
		t.Fatalf("draft costs = components %v losses %v extra %v total %v perBoard %v",
			detail.CostComponents, detail.CostLosses, detail.CostExtra, detail.CostTotal, detail.CostPerBoard)
	}
	if detail.EstimatedCostComponents != 12.5 || detail.EstimatedCostTotal != 13.5 || detail.EstimatedCostPerBoard != 3.38 {
		t.Fatalf("draft estimates = components %v total %v perBoard %v, want 12.5/13.5/3.38",
			detail.EstimatedCostComponents, detail.EstimatedCostTotal, detail.EstimatedCostPerBoard)
	}
	if detail.Project.EstimatedCostTotal != 13.5 || detail.Project.EstimatedCostPerBoard != 3.38 ||
		detail.Project.CostTotal != 1.0 || detail.Project.CostPerBoard != 0.25 {
		t.Fatalf("draft project fields = %+v", detail.Project)
	}
	member := detail.Series.Members[0]
	if member.CostTotal != 1.0 || member.CostPerBoard != 0.25 {
		t.Fatalf("draft series member = %+v, want cost 1 perBoard .25", member)
	}

	projects, err := svc.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var listed *Project
	for i := range projects {
		if projects[i].ID == pid {
			listed = &projects[i]
			break
		}
	}
	if listed == nil {
		t.Fatal("draft project missing from ListProjects")
	}
	if listed.EstimatedCostTotal != 13.5 || listed.EstimatedCostPerBoard != 3.38 ||
		listed.CostTotal != 1.0 || listed.CostPerBoard != 0.25 || listed.LossCost != 0 {
		t.Fatalf("ListProjects draft = %+v", *listed)
	}
}

func TestGetProjectDetailComponentLocation(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	withLoc, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "10k", Footprint: "R0603", Category: "电阻", Location: "R-01-03",
	})
	if err != nil {
		t.Fatalf("create component with location: %v", err)
	}
	noLoc, err := svc.CreateComponent(ctx, ComponentInput{
		Name: "100n", Footprint: "C0603", Category: "电容", Location: "",
	})
	if err != nil {
		t.Fatalf("create component without location: %v", err)
	}

	pid := mustCreateProject(t, svc, "loc-check", 1, nil, 0)
	upload := mustUpload(t, svc, pid, "Name,Designator,Footprint,Quantity\n10k,R1,R0603,1\n100n,C1,C0603,1\n")
	if upload.Matched != 2 || upload.Total != 2 {
		t.Fatalf("upload = %+v, want matched 2 total 2", upload)
	}

	detail := mustDetail(t, svc, pid)
	for _, tc := range []struct {
		designator string
		compID     int64
		want       string
	}{
		{"R1", withLoc, "R-01-03"},
		{"C1", noLoc, ""},
	} {
		item := findItem(t, detail, tc.designator)
		if item.Component == nil {
			t.Fatalf("item %s has no bound component", tc.designator)
		}
		if item.Component.ID != tc.compID {
			t.Fatalf("item %s component id = %d, want %d", tc.designator, item.Component.ID, tc.compID)
		}
		if item.Component.Location != tc.want {
			t.Fatalf("item %s component location = %q, want %q", tc.designator, item.Component.Location, tc.want)
		}
	}
}
