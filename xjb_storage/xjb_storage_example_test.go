package xjb_storage_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0xdevelop/xjbBox/xjb_orm/xjb_orm_mysql"
	"github.com/0xdevelop/xjbBox/xjb_storage"
)

// 两种数据库的连接参数都配好，换库只改传入的枚举。
func ExampleNew() {
	directory, err := os.MkdirTemp("", "xjb_storage")
	if err != nil {
		return
	}
	defer os.RemoveAll(directory)

	cfg := xjb_storage.XJBStorageConfig{
		Sqlite: &xjb_storage.XJBStorageConfigSqlite{Path: filepath.Join(directory, "app.db")},
		Mysql: &xjb_storage.XJBStorageConfigMysql{XJBORMMysqlConfig: xjb_orm_mysql.XJBORMMysqlConfig{
			DBHost: "127.0.0.1", DBPort: 3306, DBUser: "app", DBPwd: "从密钥管理读取", DBName: "app",
		}},
	}
	storage, err := xjb_storage.New(xjb_storage.XJBStorageDBTypeSqlite, cfg) // 换成 XJBStorageDBTypeMysql 即切到 MySQL
	if err != nil {
		fmt.Println(err)
		return
	}
	defer storage.Close()

	db, err := storage.DB(context.Background())
	if err != nil {
		fmt.Println(err)
		return
	}
	var one int
	db.Raw("SELECT 1").Scan(&one)
	fmt.Println(storage.DBType(), one)
	// Output: sqlite 1
}

// 一个功能域一个实例：各有自己的连接池和主库，表名相同也不冲突，各自负责关闭。
func ExampleNew_domains() {
	directory, err := os.MkdirTemp("", "xjb_storage")
	if err != nil {
		return
	}
	defer os.RemoveAll(directory)

	open := func(name string) (*xjb_storage.XJBStorage, error) {
		return xjb_storage.New(xjb_storage.XJBStorageDBTypeSqlite, xjb_storage.XJBStorageConfig{
			Sqlite: &xjb_storage.XJBStorageConfigSqlite{Path: filepath.Join(directory, name+".db")},
		})
	}
	orderStorage, err := open("order")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer orderStorage.Close()
	stockStorage, err := open("stock")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer stockStorage.Close()

	orders, _ := orderStorage.DB(context.Background())
	stock, _ := stockStorage.DB(context.Background())
	orders.Exec("CREATE TABLE items (name TEXT)")
	stock.Exec("CREATE TABLE items (name TEXT)")
	orders.Exec("INSERT INTO items VALUES ('订单')")

	var orderItems, stockItems int64
	orders.Table("items").Count(&orderItems)
	stock.Table("items").Count(&stockItems)
	fmt.Println(orderItems, stockItems)
	// Output: 1 0
}
