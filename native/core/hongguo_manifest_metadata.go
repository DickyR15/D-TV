package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

)

// Internal API 1 metadata contract. Only a separately authorized, exact
// read-only endpoint may be supplied by the application, never by the module
// manifest. No default online endpoint or playback transport is configured.
type manifestV1MetadataHost struct {
	client *http.Client
	approved map[string]bool
}

func (h manifestV1MetadataHost) read(ctx context.Context, address string) (map[string]any, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || !h.approved[address] || h.client == nil {
		return nil, errors.New("metadata endpoint not approved")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil { return nil, err }
	req.Header.Set("Accept", "application/json")
	client := *h.client
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil { return nil, errors.New("metadata transport failed") }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK { return nil, errors.New("metadata request not authorized or unavailable") }
	const maxBody = 512 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil || len(body) > maxBody || !json.Valid(body) { return nil, errors.New("invalid metadata response") }
	return map[string]any{"status": response.StatusCode, "body": string(body), "headers": map[string]string{"content-type": response.Header.Get("Content-Type")}}, nil
}

// Testable synchronous CommonJS metadata host. No executable module is
// registered as a live provider by this layer. No account, signing, device,
// credential, media, decryption or unrestricted network capability is exposed.
func (h manifestV1MetadataHost) invoke(parent context.Context, script, method string, args ...any) (result json.RawMessage, err error) {
	switch method {
	case "catalogPage", "search", "detail", "rankingPage":
	default:
		return nil, errors.New("unsupported metadata operation")
	}
	if len(script) == 0 || len(script) > 512<<10 { return nil, errors.New("invalid module size") }
	runtime,e:=newManifestV1RuntimeWithTimeout(parent,4*time.Second)
	if e!=nil{return nil,e}
	defer func(){if e:=runtime.close();e!=nil{result,err=nil,e}}()
	vm:=runtime.vm
	grants:=map[string]manifestHTTPGrant{}
	for address,approved:=range h.approved{if approved{grants[address]=manifestHTTPGrant{methods:map[string]bool{"GET":true}}}}
	broker:=manifestHTTPHost{client:h.client,grants:grants,limit:4,jsonOnly:true}
	if e:=broker.install(runtime);e!=nil{return nil,e}
	if e:=runtime.load(script);e!=nil{return nil,e}
	encoded, e := json.Marshal(args)
	if e != nil || len(encoded) > 16<<10 { return nil, errors.New("invalid metadata arguments") }
	if e = vm.Set("__manifestMethod", method); e != nil { return nil, e }
	if e = vm.Set("__manifestArgs", string(encoded)); e != nil { return nil, e }
	value, e := vm.RunString(`(function(){
		const fn=module.exports[__manifestMethod];
		if(typeof fn!=="function")throw Error("missing export");
		const result=fn.apply(module.exports,JSON.parse(__manifestArgs));
		if(!result||typeof result.then==="function")throw Error("synchronous result required");
		return JSON.stringify(result);
	})()`)
	if e != nil { return nil, errors.New("metadata invocation failed") }
	raw := []byte(value.String())
	if len(raw) > 512<<10 || !json.Valid(raw) { return nil, errors.New("invalid metadata output") }
	return json.RawMessage(raw), nil
}

type manifestV1DramaPage struct {
	Items []Drama `json:"items"`
	HasMore bool `json:"hasMore"`
	Warning string `json:"warning"`
}
type manifestV1Detail struct {
	Drama Drama `json:"drama"`
	Chapters []Chapter `json:"chapters"`
}
type manifestV1RankItem struct {
	Rank int `json:"rank"`
	Drama Drama `json:"drama"`
	Metric string `json:"metric"`
}
type manifestV1RankPage struct {
	Items []manifestV1RankItem `json:"items"`
	HasMore bool `json:"hasMore"`
	TotalPages int `json:"totalPages"`
	UpdatedText string `json:"updatedText"`
}

func manifestV1DramaValid(drama Drama) bool {
	return drama.Source == sourceHongguo && hongguoExactID(drama.SourceID) != "" &&
		drama.ID == providerDramaID(sourceHongguo, drama.SourceID) &&
		strings.TrimSpace(drama.Title) != "" && len(drama.Title) <= 512
}

func decodeManifestV1DramaPage(raw json.RawMessage) (manifestV1DramaPage, error) {
	var page manifestV1DramaPage
	if json.Unmarshal(raw, &page) != nil || page.Items == nil || len(page.Items)>500 || len(page.Warning)>1024 { return page, errors.New("invalid metadata page") }
	seen := map[string]bool{}
	for i, drama := range page.Items {
		if !manifestV1DramaValid(drama) || seen[drama.ID] { return manifestV1DramaPage{}, errors.New("invalid or duplicate drama identity") }
		seen[drama.ID] = true
		page.Items[i].EpisodesVerified = false
	}
	return page, nil
}

// Detail metadata can only decorate existing native chapters; never adopt
// JS-supplied media URLs, access flags, keys or a new episode identity.
func decodeManifestV1Detail(raw json.RawMessage, sourceID string, native []Chapter) (manifestV1Detail, error) {
	var detail manifestV1Detail
	if json.Unmarshal(raw, &detail) != nil || !manifestV1DramaValid(detail.Drama) || detail.Drama.SourceID != sourceID || len(detail.Chapters)>10000 || !hongguoChaptersValid(sourceID,native) {
		return manifestV1Detail{}, errors.New("invalid detail identity")
	}
	if len(detail.Chapters) != len(native) { return manifestV1Detail{}, errors.New("unverified chapter count") }
	for i, chapter := range detail.Chapters {
		if chapter.ID != native[i].ID { return manifestV1Detail{}, errors.New("unverified chapter identity") }
	}
	detail.Chapters = append([]Chapter(nil),native...)
	detail.Drama.EpisodesVerified = false
	return detail,nil
}

func decodeManifestV1RankPage(raw json.RawMessage) (manifestV1RankPage,error) {
	var page manifestV1RankPage
	if json.Unmarshal(raw,&page)!=nil || page.Items==nil || len(page.Items)>500 || page.TotalPages<0 || len(page.UpdatedText)>256 {return page,errors.New("invalid ranking page")}
	seen := map[string]bool{}
	for i, item := range page.Items {
		if item.Rank<1 || !manifestV1DramaValid(item.Drama) || seen[item.Drama.ID] || len(item.Metric)>256 {return manifestV1RankPage{},errors.New("invalid ranking item")}
		seen[item.Drama.ID]=true
		page.Items[i].Drama.EpisodesVerified=false
	}
	return page,nil
}
