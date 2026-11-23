@echo off
chcp 65001 >nul
setlocal enabledelayedexpansion
cd /d "%~dp0"

REM 用法：build-release.cmd [windows|linux]
REM   不带参数时构建 Windows amd64 版本。
set "TARGET_OS=%~1"
if /i "%TARGET_OS%"=="" set "TARGET_OS=windows"

if /i "%TARGET_OS%"=="linux" (
    set "GOOS=linux"
    set "BIN=cloudreve"
) else (
    set "TARGET_OS=windows"
    set "GOOS=windows"
    set "BIN=cloudreve.exe"
)

set "VERSION=4.21.13"
set "ROOT=%cd%"
set "WEB=%ROOT%\web"
set "SRC=%ROOT%\src"
set "OUT=%ROOT%\release\cloudreve_%VERSION%_%TARGET_OS%_amd64"

echo ================================================================
echo   Cloudreve-New %VERSION%  一键构建（%TARGET_OS%/amd64）
echo   项目目录 : %ROOT%
echo   产物目录 : %OUT%
echo ================================================================
echo.

REM ---------------- 1. 环境检查 ----------------
echo [1/6] 检查构建环境 ...
where node >nul 2>nul
if errorlevel 1 (
    echo   [错误] 未找到 node，请先安装 Node.js 20 或更高版本。
    goto :fail
)
where go >nul 2>nul
if errorlevel 1 (
    echo   [错误] 未找到 go，请先安装 Go 1.26（go.mod 要求 1.26.0）。
    goto :fail
)
where python >nul 2>nul
if errorlevel 1 (
    echo   [错误] 未找到 python。打包静态资源需要它，请先安装：
    echo          winget install Python.Python.3.12
    goto :fail
)
echo   node:
node -v
echo   go:
go version
echo   python:
python --version
echo.

REM ---------------- 2. 前端依赖 ----------------
echo [2/6] 安装前端依赖 ...
cd /d "%WEB%"
where pnpm >nul 2>nul
if errorlevel 1 (
    echo   使用 npx 临时调用 pnpm@9.15.9 ...
    call npx --yes pnpm@9.15.9 install
) else (
    call pnpm install
)
if errorlevel 1 (
    echo   [错误] 前端依赖安装失败。
    goto :fail
)
echo.

REM ---------------- 3. 前端构建 ----------------
echo [3/6] 构建前端（vite build）...
call npx --yes pnpm@9.15.9 build
if not exist "%WEB%\build\index.html" (
    echo   [错误] 前端构建产物缺失：%WEB%\build\index.html
    goto :fail
)
echo.

REM ---------------- 4. 打包 assets.zip ----------------
echo [4/6] 打包静态资源（assets/build 层级 + version.json）...
cd /d "%ROOT%"
python "%ROOT%\scripts\pack_assets.py"
if errorlevel 1 (
    echo   [错误] assets.zip 生成失败。
    goto :fail
)
if not exist "%SRC%\application\statics\assets.zip" (
    echo   [错误] assets.zip 不存在。
    goto :fail
)
echo.

REM ---------------- 5. 后端编译 ----------------
echo [5/6] 编译后端（%TARGET_OS%/amd64，版本 %VERSION%）...
if not exist "%OUT%" mkdir "%OUT%"
cd /d "%SRC%"
set "CGO_ENABLED=0"
set "GOOS=%GOOS%"
set "GOARCH=amd64"
go build -trimpath -ldflags "-s -w -X github.com/cloudreve/Cloudreve/v4/application/constants.BackendVersion=%VERSION%" -o "%OUT%\%BIN%" .
if errorlevel 1 (
    echo   [错误] 后端编译失败，请把上方 go build 的报错发回以便修复。
    goto :fail
)

REM ---------------- 6. 汇总 ----------------
echo.
echo [6/6] 构建完成
echo.
echo   版本 : %VERSION%
echo   产物 : %OUT%\%BIN%
for %%F in ("%OUT%\%BIN%") do echo   大小 : %%~zF 字节
echo.
echo   部署步骤：
echo     1) 备份线上可执行文件与数据（数据库、上传目录）
echo     2) 停止服务
echo     3) 用 %OUT%\%BIN% 覆盖线上文件
echo     4) 启动服务，观察启动日志中是否出现：
echo          Failed to add column ...
echo          Failed to execute additive schema statement ...
echo          Static resource version mismatch ...
echo     5) 登录后检查：
echo          /settings?tab=finance   财务页与积分记录
echo          /shop                   商店与容量包
echo          用户菜单                 使用其他账号
echo          管理端 - 实名认证          模板 / 记录
echo.
echo   可用 deploy-upload.cmd 自动上传到 Linux 服务器。
echo.
if not "%NOPAUSE%"=="1" pause
exit /b 0

:fail
echo.
if not "%NOPAUSE%"=="1" pause
exit /b 1