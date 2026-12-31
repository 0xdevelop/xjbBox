/*
Package xjb_excel Excel处理工具
*/
package xjb_excel

import (
	"fmt"

	"github.com/0xdevelop/xjbBox/xjb_files"
	"github.com/xuri/excelize/v2"
)

// CreateExcelFile
// tableTitle := map[string]string{
func CreateExcelFile(dir_path string, file_name string, tableTitle map[string]string) {
	xjb_files.XJBCheckDirisNoneToCreate(dir_path)
	f := excelize.NewFile()
	index, _ := f.NewSheet("Sheet1")
	f.SetActiveSheet(index)
	for k, v := range tableTitle {
		f.SetCellValue("Sheet1", k, v)
	}
	if err := f.SaveAs(dir_path + "/" + file_name + ".xlsx"); err != nil {
		fmt.Println(err)
	}
}

func AppendData(dir_path string, file_name string, valuesMap map[string]string) {
	excleFile, erra := excelize.OpenFile(dir_path + "/" + file_name + ".xlsx")
	if erra != nil {
		return
	}
	for k, v := range valuesMap {
		excleFile.SetCellValue("Sheet1", k, v)
	}

	if errb := excleFile.SaveAs(dir_path + "/" + file_name + ".xlsx"); errb != nil {
	}
}
