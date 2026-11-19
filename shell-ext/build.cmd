@echo off
rem 需要 mingw-w64 (g++ 在 PATH 里)
g++ -shared -O2 -o MirboxMenu.dll mirboxmenu.cpp -lole32 -loleaut32 -luuid -lshlwapi -static-libgcc -static-libstdc++
if errorlevel 1 (echo BUILD FAILED & exit /b 1)
echo built: MirboxMenu.dll
