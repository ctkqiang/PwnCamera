module github.com/ctkqiang/pwncamera

// 1.22 是「能用」与「好装」的交点：本仓库只用到泛型、os.CreateTemp、
// errors.Is 这类成熟 API；把下限压到 1.22，Termux 与各发行版的 Go
// 都能直接 go install，CI 的 setup-go 也不会因为找不到小版本号失败。
go 1.22

require gopkg.in/yaml.v3 v3.0.1
