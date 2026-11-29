package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
)

// asyncBindingsJS defines window.<name>(...) for every bindAsync binding:
// the call starts the Go side through the synchronous __start_<name>
// binding, which returns at once, and the promise settles when the Go
// goroutine reports back through __asyncDone.
const asyncBindingsJS = `(function () {
	var pending = {}, next = 0;
	window.__asyncDone = function (id, err, res) {
		var p = pending[id];
		delete pending[id];
		if (!p) return;
		if (err !== null) p.reject(err); else p.resolve(res);
	};
	window.__bindAsync = function (name) {
		window[name] = function () {
			var args = Array.prototype.slice.call(arguments);
			return new Promise(function (resolve, reject) {
				var id = ++next;
				pending[id] = { resolve: resolve, reject: reject };
				window['__start_' + name](id, args).catch(function (e) {
					delete pending[id];
					reject(e);
				});
			});
		};
	};
})();`

type asyncWebView interface {
	Init(string)
	Bind(string, interface{}) error
	Dispatch(func())
	Eval(string)
}

// bindAsync runs slow handlers away from the UI thread. The handler must
// return either an error or a value and an error.
func bindAsync(w asyncWebView, name string, fn interface{}) error {
	v := reflect.ValueOf(fn)
	t := v.Type()
	w.Init("window.__bindAsync(" + strconv.Quote(name) + ");")
	return w.Bind("__start_"+name, func(id int, raw []json.RawMessage) error {
		if len(raw) != t.NumIn() {
			return fmt.Errorf("%s: want %d arguments, got %d", name, t.NumIn(), len(raw))
		}
		args := make([]reflect.Value, len(raw))
		for i := range raw {
			p := reflect.New(t.In(i))
			if err := json.Unmarshal(raw[i], p.Interface()); err != nil {
				return err
			}
			args[i] = p.Elem()
		}
		go func() {
			out := v.Call(args)
			errV, res := out[len(out)-1], interface{}(nil)
			if len(out) == 2 {
				res = out[0].Interface()
			}
			js := fmt.Sprintf("window.__asyncDone(%d, null, null)", id)
			if !errV.IsNil() {
				msg, _ := json.Marshal(errV.Interface().(error).Error())
				js = fmt.Sprintf("window.__asyncDone(%d, %s)", id, msg)
			} else if b, err := json.Marshal(res); err == nil {
				js = fmt.Sprintf("window.__asyncDone(%d, null, %s)", id, b)
			}
			w.Dispatch(func() { w.Eval(js) })
		}()
		return nil
	})
}
