package medcare

import (
	"testing"
	"time"
)

func TestEnrichEventsMedicineIncludesCurrentStock(t *testing.T) {
	db := newPlanTestDB(t)
	medicine := Medicine{BookID: 1, Name: "测试药品", Category: CatOral, Unit: "片", StockQuantity: 12.5, CreatedBy: 1}
	if err := db.Create(&medicine).Error; err != nil {
		t.Fatal(err)
	}
	archivedAt := time.Now()
	archived := Medicine{BookID: 1, Name: "已删除药品", Category: CatOral, Unit: "片", StockQuantity: 3, ArchivedAt: &archivedAt, CreatedBy: 1}
	if err := db.Create(&archived).Error; err != nil {
		t.Fatal(err)
	}
	otherBook := Medicine{BookID: 2, Name: "别的用药本药品", Category: CatOral, Unit: "片", StockQuantity: 99, CreatedBy: 1}
	if err := db.Create(&otherBook).Error; err != nil {
		t.Fatal(err)
	}

	dtos := []DoseEventDTO{
		{MedicineID: medicine.ID},
		{MedicineID: archived.ID},
		{MedicineID: otherBook.ID},
		{MedicineID: 999999},
	}
	enrichEventsMedicine(db, 1, dtos)

	if dtos[0].MedicineMissing || dtos[0].StockQuantity != 12.5 || dtos[0].StockUnit != "片" || dtos[0].MedicineCategory != medicine.Category {
		t.Fatalf("正常药品库存信息不正确: %+v", dtos[0])
	}
	for _, index := range []int{1, 2, 3} {
		if !dtos[index].MedicineMissing || dtos[index].StockQuantity != 0 || dtos[index].StockUnit != "" {
			t.Fatalf("缺失药品应标记且不回传库存: %+v", dtos[index])
		}
	}
}
