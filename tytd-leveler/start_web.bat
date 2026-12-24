@echo off
chcp 65001 >nul
cd /d "%~dp0"
if not exist "build\tytd_personal.exe" (
    echo [!] Chua co file build\tytd_personal.exe — dang tu dong build...
    go build -tags "osusergo netgo sqlcipher noantidebug" -o build\tytd_personal.exe .\cmd\main.go
    if errorlevel 1 (
        echo [!] Build that bai!
        pause
        exit /b 1
    )
)
echo Dang khoi dong TYTD Personal Multi-Account Web UI tai http://127.0.0.1:8080 ...
start "" http://127.0.0.1:8080
build\tytd_personal.exe -port 8080 -db data.dat
pause
