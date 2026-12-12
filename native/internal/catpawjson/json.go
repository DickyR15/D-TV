package catpawjson

import "github.com/dop251/goja"

// Install provides CatPaw-compatible long integer handling for offline display
// metadata. No network or media authorization capability is installed.
func Install(vm *goja.Runtime) error {
	_, err := vm.RunString(`(function(){
  const parse=JSON.parse;
  JSON.parse=function(input,reviver){
    if(typeof input!=="string"||!/\d{15,}/.test(input))return parse(input,reviver);
    if(input.length>8388608)throw Object.assign(Error("JSON input limit"),{code:"JSON_INPUT_LIMIT"});
    // Validate before rewriting, so malformed numbers remain invalid JSON.
    parse(input);
    const rewritten=input.replace(/"(?:\\[\s\S]|[^"\\])*"|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/g,function(token){
      return /^-?[1-9]\d{14,}$/.test(token)?'"'+token+'"':token;
    });
    return parse(rewritten,reviver);
  };
})();`)
	return err
}
