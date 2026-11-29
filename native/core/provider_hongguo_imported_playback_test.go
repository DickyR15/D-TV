package core
import "testing"
func TestHongguoImportedPublicChoice(t *testing.T){
 a:=providerMedia{URL:"https://example.test/a.mp4",Quality:720}
 b:=providerMedia{URL:"https://example.test/b.mp4",Quality:1080,Referer:"https://hongguoduanju.com/"}
 approved:=a
 approved.Variants=[]providerMedia{a,b}
 selected,err:=hongguoImportedPublicChoice(approved,b.URL)
 if err!=nil||selected.URL!=b.URL||selected.Quality!=1080||selected.Referer!=b.Referer||len(selected.Variants)!=0{t.Fatal("approved selection not preserved")}
 if _,err=hongguoImportedPublicChoice(approved,"https://example.test/other.mp4");err==nil{t.Fatal("unapproved URL accepted")}
}
