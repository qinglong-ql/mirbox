// Mirbox 经典右键扩展（只对 FUSE 卷显示「卸载 Mirbox 磁盘」）
#define UNICODE
#define _UNICODE
#include <windows.h>
#include <shlobj.h>
#include <shlwapi.h>
#include <objbase.h>
#include <string>

static const CLSID CLSID_MirboxMenu =
    {0x7a3f9c21, 0x5b4e, 0x4c8a, {0x9e, 0x51, 0x2d, 0x77, 0x41, 0x0b, 0x8e, 0x63}};
static const wchar_t *VERB = L"卸载 Mirbox 磁盘";

static std::wstring ModuleDir(HMODULE h) {
    wchar_t buf[MAX_PATH] = {0};
    GetModuleFileNameW(h, buf, MAX_PATH);
    std::wstring p(buf);
    size_t i = p.find_last_of(L"\\/");
    return i == std::wstring::npos ? std::wstring() : p.substr(0, i);
}

class MirboxMenu : public IContextMenu, public IShellExtInit {
public:
    MirboxMenu() : ref_(1), cmdFirst_(0), isFuse_(false) {}

    // IUnknown
    STDMETHODIMP QueryInterface(REFIID riid, void **ppv) {
        if (!ppv) return E_POINTER;
        if (riid == IID_IUnknown || riid == IID_IContextMenu || riid == IID_IShellExtInit) {
            *ppv = static_cast<IContextMenu *>(this);
            AddRef();
            return S_OK;
        }
        *ppv = nullptr;
        return E_NOINTERFACE;
    }
    STDMETHODIMP_(ULONG) AddRef() { return InterlockedIncrement(&ref_); }
    STDMETHODIMP_(ULONG) Release() {
        ULONG n = InterlockedDecrement(&ref_);
        if (n == 0) delete this;
        return n;
    }

    // IShellExtInit
    STDMETHODIMP Initialize(LPCITEMIDLIST, IDataObject *data, HKEY) {
        if (!data) return E_INVALIDARG;
        FORMATETC fe = {CF_HDROP, nullptr, DVASPECT_CONTENT, -1, TYMED_HGLOBAL};
        STGMEDIUM stg = {0};
        if (FAILED(data->GetData(&fe, &stg))) return S_OK;
        HDROP drop = (HDROP)GlobalLock(stg.hGlobal);
        if (drop) {
            wchar_t path[MAX_PATH] = {0};
            if (DragQueryFileW(drop, 0, path, MAX_PATH)) {
                root_ = path;
                if (root_.size() >= 2 && root_[1] == L':') {
                    std::wstring r = root_.substr(0, 3); // "Z:\"
                    wchar_t fs[MAX_PATH] = {0};
                    if (GetVolumeInformationW(r.c_str(), nullptr, 0, nullptr, nullptr, nullptr, fs, MAX_PATH)) {
                        isFuse_ = (_wcsicmp(fs, L"FUSE") == 0);
                    }
                    root_ = r;
                }
            }
            GlobalUnlock(stg.hGlobal);
        }
        ReleaseStgMedium(&stg);
        return S_OK;
    }

    // IContextMenu
    STDMETHODIMP QueryContextMenu(HMENU menu, UINT index, UINT cmdFirst, UINT, UINT flags) {
        cmdFirst_ = cmdFirst;
        if (!isFuse_ || (flags & CMF_DEFAULTONLY)) return MAKE_HRESULT(SEVERITY_SUCCESS, 0, 0);
        InsertMenuW(menu, index, MF_BYPOSITION | MF_STRING, cmdFirst, VERB);
        return MAKE_HRESULT(SEVERITY_SUCCESS, 0, 1);
    }

    STDMETHODIMP InvokeCommand(LPCMINVOKECOMMANDINFO info) {
        if (!info) return E_INVALIDARG;
        if (HIWORD(info->lpVerb) != 0) return E_INVALIDARG;
        if (LOWORD(info->lpVerb) != 0) return E_INVALIDARG;
        std::wstring exe = ModuleDir(GetModuleHandleW(nullptr)) + L"\\Mirbox.exe";
        std::wstring args = L"--unmount \"" + root_ + L"\"";
        SHELLEXECUTEINFOW sei = {0};
        sei.cbSize = sizeof(sei);
        sei.fMask = SEE_MASK_NOCLOSEPROCESS | SEE_MASK_FLAG_NO_UI;
        sei.lpFile = exe.c_str();
        sei.lpParameters = args.c_str();
        sei.nShow = SW_HIDE;
        if (!ShellExecuteExW(&sei)) return E_FAIL;
        if (sei.hProcess) CloseHandle(sei.hProcess);
        return S_OK;
    }

    STDMETHODIMP GetCommandString(UINT_PTR id, UINT type, UINT *, LPSTR name, UINT) {
        if (id != 0) return E_INVALIDARG;
        if (type == GCS_VERBW) {
            wcscpy_s((wchar_t *)name, 64, L"MirboxUnmount");
            return S_OK;
        }
        if (type == GCS_HELPTEXTW) {
            wcscpy_s((wchar_t *)name, 128, VERB);
            return S_OK;
        }
        return E_NOTIMPL;
    }

private:
    ~MirboxMenu() {}
    LONG ref_;
    UINT cmdFirst_;
    bool isFuse_;
    std::wstring root_;
};

class Factory : public IClassFactory {
public:
    STDMETHODIMP QueryInterface(REFIID riid, void **ppv) {
        if (!ppv) return E_POINTER;
        if (riid == IID_IUnknown || riid == IID_IClassFactory) {
            *ppv = static_cast<IClassFactory *>(this);
            AddRef();
            return S_OK;
        }
        *ppv = nullptr;
        return E_NOINTERFACE;
    }
    STDMETHODIMP_(ULONG) AddRef() { return 2; }
    STDMETHODIMP_(ULONG) Release() { return 1; }
    STDMETHODIMP CreateInstance(IUnknown *outer, REFIID riid, void **ppv) {
        if (outer) return CLASS_E_NOAGGREGATION;
        MirboxMenu *m = new MirboxMenu();
        HRESULT hr = m->QueryInterface(riid, ppv);
        m->Release();
        return hr;
    }
    STDMETHODIMP LockServer(BOOL) { return S_OK; }
};

STDAPI DllGetClassObject(REFCLSID rclsid, REFIID riid, void **ppv) {
    if (!IsEqualCLSID(rclsid, CLSID_MirboxMenu)) return CLASS_E_CLASSNOTAVAILABLE;
    Factory *f = new Factory();
    HRESULT hr = f->QueryInterface(riid, ppv);
    f->Release();
    return hr;
}

STDAPI DllCanUnloadNow() { return S_OK; }

BOOL WINAPI DllMain(HINSTANCE, DWORD, LPVOID) { return TRUE; }
