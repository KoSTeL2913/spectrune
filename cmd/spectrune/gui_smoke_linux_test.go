package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/webview/webview_go"
)

// Opt-in integration test against the installed daemon and a real WebKit view.
// Run under xvfb with SPECTRUNE_GUI_SMOKE=1 and access to the control socket.
func TestGUIBindingsSmoke(t *testing.T) {
	if os.Getenv("SPECTRUNE_GUI_SMOKE") != "1" {
		t.Skip("requires a display and installed daemon")
	}
	c, err := ipcDial()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Call("Bridge.SaveDomainList", DomainListSaveRequest{Name: "audit-ui-list", Domains: []string{"example.test"}}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	defer c.Call("Bridge.DeleteDomainList", "audit-ui-list", &struct{}{})
	defer c.Call("Bridge.SetDomainRoute", DomainRouteRequest{List: "audit-ui-list"}, &struct{}{})
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := webview.New(true)
	defer w.Destroy()
	w.SetSize(613, 700, webview.HintNone)
	defer bindAPI(w)()
	var result string
	if err := w.Bind("auditComplete", func(s string) { result = s; w.Dispatch(func() { w.Terminate() }) }); err != nil {
		t.Fatal(err)
	}
	w.Init(`window.auditErrors=[]; window.addEventListener('error',function(e){auditErrors.push(e.message)}); window.addEventListener('unhandledrejection',function(e){auditErrors.push(String(e.reason))}); window.addEventListener('load',function(){setTimeout(function(){Promise.all([listProfiles(),getState(),getRunningVersion(),listInstalledApps()]).then(function(r){
 var originalText=document.body.innerText;
 var profile=r[0].find(function(name){return name!==r[1].ProfileName;});
 if (!profile) {auditComplete(JSON.stringify({errors:['An inactive profile is required']}));return;}
 openEdit(profile, 'domains');
 setTimeout(function(){
 var row=Array.from(document.querySelectorAll('#domains-list li')).find(function(li){return li.querySelector('.app-name-wrap') && li.querySelector('.app-name-wrap').textContent==='audit-ui-list'});
 var select=row && row.querySelector('select');
 if (!select) {auditComplete(JSON.stringify({errors:['Domain route selector missing']}));return;}
 select.value=profile;select.dispatchEvent(new Event('change'));
 setTimeout(function(){
   var updated=Array.from(document.querySelectorAll('#domains-list li')).find(function(li){return li.querySelector('.app-name-wrap') && li.querySelector('.app-name-wrap').textContent==='audit-ui-list';});
   var toggle=updated && updated.querySelector('input[type=checkbox]');
   if (!toggle || toggle.disabled || !toggle.checked) {auditComplete(JSON.stringify({errors:['Bound list toggle is unavailable']}));return;}
   toggle.click();
   setTimeout(function(){getDomainRoutes().then(function(routes){
     var route=routes['audit-ui-list'];
     auditComplete(JSON.stringify({profiles:r[0],state:r[1],version:r[2],apps:r[3].length,errors:auditErrors,text:originalText,routeApplied:route && route.Profile===profile && route.Disabled===true}));
   }).catch(function(e){auditComplete(JSON.stringify({errors:[String(e)]}));});},1000);
 },1000);
 },1000);
 }).catch(function(e){auditComplete(JSON.stringify({errors:[String(e)]}));});},2500);});`)

	p := filepath.Join(t.TempDir(), "ui.html")
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(webUIHTML, "%%VERSION%%", appVersion)), 0600); err != nil {
		t.Fatal(err)
	}
	w.Navigate("file://" + p)
	timer := time.AfterFunc(20*time.Second, func() { w.Dispatch(func() { w.Terminate() }) })
	defer timer.Stop()
	w.Run()
	if result == "" {
		t.Fatal("GUI did not complete RPC round trip within 20 seconds")
	}
	var r struct {
		RouteApplied bool
		Profiles     []string
		Version      string
		Apps         int
		Errors       []string
		Text         string
	}
	if err := json.Unmarshal([]byte(result), &r); err != nil {
		t.Fatal(err)
	}
	t.Logf("version=%s profiles=%v apps=%d text=%s", r.Version, r.Profiles, r.Apps, r.Text)
	if len(r.Errors) > 0 {
		t.Fatalf("JavaScript errors: %v", r.Errors)
	}
	if !r.RouteApplied {
		t.Error("UI did not disable the list while retaining its route")
	}
	for _, n := range r.Profiles {
		if !strings.Contains(r.Text, n) {
			t.Errorf("saved profile %q missing from rendered UI", n)
		}
	}
}

// A stalled profile save must still let the page process another event.
func TestProfileSaveKeepsWindowResponsive(t *testing.T) {
	if os.Getenv("SPECTRUNE_GUI_SMOKE") != "1" {
		t.Skip("requires a WebKit display")
	}
	// WebKitGTK must start on the same OS thread that first initialized it.
	// A fresh process also lets this test run alongside the other GUI smoke test.
	const childEnv = "SPECTRUNE_PROFILE_SAVE_SMOKE_CHILD"
	if os.Getenv(childEnv) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestProfileSaveKeepsWindowResponsive$", "-test.timeout=20s")
		cmd.Env = append(os.Environ(), childEnv+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("WebKit smoke test: %v\n%s", err, out)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := webview.New(false)
	defer w.Destroy()
	async := &linuxAsyncWebView{WebView: w}
	defer async.close()

	saveStarted := make(chan struct{})
	releaseSave := make(chan struct{})
	var released bool
	release := func() {
		if !released {
			close(releaseSave)
			released = true
		}
	}
	defer release()
	w.Init(asyncBindingsJS)
	if err := bindAsync(async, "saveProfile", func() error {
		close(saveStarted)
		select {
		case <-releaseSave:
			return nil
		case <-time.After(3 * time.Second):
			return os.ErrDeadlineExceeded
		}
	}); err != nil {
		t.Fatal(err)
	}
	var responsive, saved bool
	if err := w.Bind("otherUIEvent", func() bool {
		select {
		case <-saveStarted:
			responsive = true
			release()
		default:
		}
		return responsive
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.Bind("saveCompleted", func(ok bool) {
		saved = ok && responsive
		w.Terminate()
	}); err != nil {
		t.Fatal(err)
	}
	w.SetHtml(`<script>
		var timer = setInterval(function () {
			otherUIEvent().then(function (started) { if (started) clearInterval(timer); });
		}, 30);
		saveProfile().then(function () { saveCompleted(true); }, function () { saveCompleted(false); });
	</script>`)
	timeout := time.AfterFunc(10*time.Second, func() { async.Dispatch(w.Terminate) })
	defer timeout.Stop()
	w.Run()
	if !saved {
		t.Fatal("profile save prevented another UI event from being processed")
	}
}
