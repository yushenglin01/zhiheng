package relay
import(
 "bytes"
 "testing"
 "time"
)
func TestPrivateEnvelopes(t *testing.T){
 key:=bytes.Repeat([]byte{1},32)
 body:=[]byte(`{"x":1}`)
 h,e:=Headers(key,2,"office",body)
 now:=time.Now()
 prefix:=Prefix(2,"office")
 if e!=nil||!Valid(key,h,prefix,body,now){t.Fatal("valid message",e)}
 if Valid(key,h,prefix,body,now.Add(6*time.Minute))||Valid(key,h,prefix,body,now.Add(-6*time.Minute))||Valid(key,h,Prefix(0,"office"),body,now)||Valid(key,h,prefix,[]byte("{}"),now)||Valid(key,h,"msg_",body,now){t.Fatal("accepted changed message or context")}
 h.Add("Webhook-Id",h.Get("Webhook-Id"))
 if Valid(key,h,prefix,body,now){t.Fatal("accepted duplicate header")}
}
