package core

import "errors"

// The imported script selects an existing official public candidate only.
// Native authorization, transport headers and metadata remain authoritative.
func hongguoImportedPublicChoice(approved providerMedia, selected string)(providerMedia,error){
 for _,candidate:=range approved.Variants {
  if candidate.URL==selected && isProviderHTTPMediaURL(candidate.URL) {
   candidate.Variants=nil
   return candidate,nil
  }
 }
 return providerMedia{},errors.New("匯入紅果 JS 回傳的網址不在已驗證的公開分集清單")
}
