package core

import(
 "context"
 "errors"
 "testing"
 "time"
)
func TestManifestPublicPlaybackIndependent(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 task.Chapter.VideoURL=approved.Media.URL
 task.Chapter.Referer=approved.Media.Referer
 script:=`module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})`
 ctx:=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls:=0
 lookup:=func(_ context.Context,series,video string)(providerMedia,error){
  calls++
  if series!=approved.SeriesID||video!=approved.VideoID{t.Fatal("wrong episode requested")}
  return approved.Media,nil
 }
 media,jsOK,e:=manifestPublicPlayback(ctx,task,script,lookup)
 if e!=nil||!jsOK||media.URL!=approved.Media.URL||calls!=1{t.Fatal("public media not resolved independently",e,calls)}
 task.Chapter.VIP=true
 if _,_,e=manifestPublicPlayback(ctx,task,script,lookup);e==nil||calls!=1{t.Fatal("protected episode requested")}
 task.Chapter.VIP=false
 denied:=errors.New("public scope not established")
 if _,_,e=manifestPublicPlayback(ctx,task,script,func(context.Context,string,string)(providerMedia,error){return providerMedia{},denied});!errors.Is(e,denied){t.Fatal("unverified scope accepted")}
}

func TestManifestDirectProjectsOnlyVerifiedMedia(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 task.Chapter.VideoURL="hongguo-cenc://"+approved.VideoID
 script:=`module.exports.resolveMedia=task=>{if(task.chapter.videoUrl!=="https://media.example.test/approved.mp4")throw Error("verified URL missing");return host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})}`
 ctx:=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls:=0
 verify:=func(context.Context,string,string)(providerMedia,error){calls++;return approved.Media,nil}
 media,jsOK,e:=manifestPublicPlayback(ctx,task,script,verify)
 if e!=nil||!jsOK||media.URL!=approved.Media.URL||calls!=1{t.Fatal("verified direct route failed",e,calls)}
 script=`module.exports.resolveMedia=()=>{throw Error("fixture failure")}`
 ctx=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls=0
 media,jsOK,e=manifestPublicPlayback(ctx,task,script,verify)
 if e==nil||jsOK||calls!=1||media.URL!=""{t.Fatal("module failure returned public fallback or retried verification",e,calls)}
 script=`module.exports.resolveMedia=()=>({url:"https://other.example.test/denied.mp4"})`
 ctx=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls=0
 if _,e=manifestV1ResolveDirect(ctx,task,script,func(context.Context)(providerMedia,error){calls++;return approved.Media,nil});e==nil||calls!=1{t.Fatal("unapproved module media accepted",e,calls)}
}

func TestManifestPublicPlaybackReadHost(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 const script=`module.exports.resolveMedia=task=>{
  const id=task.dramaId.split(":")[1], vid=task.chapter.id.split(":").pop();
  const address="https://dtv.invalid/api/v1/public-media/"+id+"/"+vid;
  const first=JSON.parse(host.fetch({url:address}).body);
  const second=JSON.parse(host.fetchText({url:address}).body);
  if(first.seriesId!==id||first.videoId!==vid||first.url!==second.url)throw Error("media identity mismatch");
  return host.finishMedia({url:first.url,referer:first.referer});
 }`
 ctx:=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls:=0
 lookup:=func(_ context.Context,series,video string)(providerMedia,error){
  calls++
  if series!=approved.SeriesID||video!=approved.VideoID{t.Fatal("wrong episode verified")}
  return approved.Media,nil
 }
 media,ok,err:=manifestPublicPlayback(ctx,task,script,lookup)
 if err!=nil||!ok||media.URL!=approved.Media.URL||calls!=1{t.Fatal("public read host failed",err,calls)}
 for _,bad:=range []string{
  `module.exports.resolveMedia=()=>host.fetch({url:"https://other.example.test/api"})`,
  `module.exports.resolveMedia=()=>host.fetch({url:"https://dtv.invalid/api/v1/public-media/1234567890123456789/1234567890123456791"})`,
  `module.exports.resolveMedia=()=>host.fetch({url:"https://dtv.invalid/api/v1/public-media/1234567890123456789/1234567890123456790",method:"POST"})`,
  `module.exports.resolveMedia=()=>host.fetch({url:"https://dtv.invalid/api/v1/public-media/1234567890123456789/1234567890123456790",headers:{Authorization:"test"}})`,
 }{
  calls=0
  ctx=context.WithValue(context.Background(),manifestRankingScriptKey{},bad)
  if _,_,err=manifestPublicPlayback(ctx,task,bad,lookup);err==nil||calls!=1{t.Fatal("unapproved request escaped fixed verifier scope",err,calls)}
 }
 ctx=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 denied:=errors.New("public scope denied")
 if _,_,err=manifestPublicPlayback(ctx,task,script,func(context.Context,string,string)(providerMedia,error){return providerMedia{},denied});!errors.Is(err,denied){t.Fatal("scope denial lost",err)}
 protected:=approved.Media
 protected.CENCKey=[]byte{1}
 if _,_,err=manifestPublicPlayback(ctx,task,script,func(context.Context,string,string)(providerMedia,error){return protected,nil});err==nil{t.Fatal("protected media exposed")}
}

func TestManifestDirectUntrustedScriptDoesNotVerify(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 calls:=0
 if _,err:=manifestV1ResolveDirect(context.Background(),task,"module.exports.resolveMedia=()=>null",func(context.Context)(providerMedia,error){
  calls++;return approved.Media,nil
 });err==nil||calls!=0{t.Fatal("untrusted script reached verifier",err,calls)}
}

func TestManifestPublicVerificationDiagnosticCodes(t *testing.T){
 for _,tc:=range []struct{err error;want string}{
  {errHongguoPublicMediaMissing,"public_media_missing"},
  {context.Canceled,"canceled"},
  {context.DeadlineExceeded,"timeout"},
  {errors.New("private provider diagnostic"),"public_verification_failed"},
 }{
  if got:=manifestPublicVerificationCode(tc.err);got!=tc.want{t.Fatalf("verification code=%q want=%q",got,tc.want)}
 }
}

func TestManifestPublicPlaybackCancellationTakesPriority(t *testing.T) {
 task,_:=manifestV1PlaybackFixture()
 const script=`module.exports.resolveMedia=()=>{throw Error("unexpected invocation")}`
 for _,tc:=range []struct{name string;makeContext func(context.Context)(context.Context,context.CancelFunc);want error}{
  {"cancel",context.WithCancel,context.Canceled},
  {"deadline",func(ctx context.Context)(context.Context,context.CancelFunc){return context.WithTimeout(ctx,50*time.Millisecond)},context.DeadlineExceeded},
 }{
  t.Run(tc.name,func(t *testing.T){
   parent,cancel:=tc.makeContext(context.WithValue(context.Background(),manifestRankingScriptKey{},script))
   defer cancel()
   calls:=0
   media,ok,err:=manifestPublicPlayback(parent,task,script,func(ctx context.Context,_,_ string)(providerMedia,error){
    calls++
    if tc.want==context.Canceled{cancel()}
    <-ctx.Done()
    return providerMedia{},errors.New("upstream error after context ended")
   })
   if !errors.Is(err,tc.want)||ok||media.URL!=""||calls!=1{t.Fatalf("cancellation masked or media returned: %v, %v, %d",err,ok,calls)}
  })
 }
}

func TestManifestPublicPlaybackVerifierDeadline(t *testing.T) {
 task,_:=manifestV1PlaybackFixture()
 const script=`module.exports.resolveMedia=()=>{throw Error("unexpected invocation")}`
 ctx:=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 media,ok,err:=manifestPublicPlayback(ctx,task,script,func(context.Context,string,string)(providerMedia,error){
  return providerMedia{},context.DeadlineExceeded
 })
 if !errors.Is(err,context.DeadlineExceeded)||ok||media.URL!=""{t.Fatal("deadline lost",err)}
}
