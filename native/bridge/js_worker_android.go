//go:build android

package main

/*
#include <jni.h>
#include <stdlib.h>
static jsize dtv_length(JNIEnv *env,jbyteArray input){return (*env)->GetArrayLength(env,input);}
static void dtv_copy(JNIEnv *env,jbyteArray input,jsize n,void *dst){(*env)->GetByteArrayRegion(env,input,0,n,(jbyte*)dst);}
static jbyteArray dtv_result(JNIEnv *env,void *src,jsize n){
 jbyteArray out=(*env)->NewByteArray(env,n);
 if(out!=NULL)(*env)->SetByteArrayRegion(env,out,0,n,(const jbyte*)src);
 return out;
}
static jbyteArray dtv_fetch(JNIEnv *env,jobject owner,jbyteArray input){
 jclass cls=(*env)->GetObjectClass(env,owner);
 if(cls==NULL)return NULL;
 jmethodID method=(*env)->GetMethodID(env,cls,"fetchForWorker","([B)[B");
 if(method==NULL){(*env)->ExceptionClear(env);(*env)->DeleteLocalRef(env,cls);return NULL;}
 jbyteArray out=(jbyteArray)(*env)->CallObjectMethod(env,owner,method,input);
 if((*env)->ExceptionCheck(env)){(*env)->ExceptionClear(env);out=NULL;}
 (*env)->DeleteLocalRef(env,cls);
 return out;
}
static void dtv_delete(JNIEnv *env,jobject ref){if(ref!=NULL)(*env)->DeleteLocalRef(env,ref);}
static int dtv_null(jbyteArray ref){return ref==NULL;}
*/
import "C"
import (
 "context"
 "errors"
 "runtime"
 "duanjuapp/native/jsworker"
 "unsafe"
)

//export Java_com_dickyr15_dtv_DtvJsWorkerService_nativeEvaluate
func Java_com_dickyr15_dtv_DtvJsWorkerService_nativeEvaluate(env *C.JNIEnv, owner C.jobject, input C.jbyteArray) C.jbyteArray {
 var empty C.jbyteArray
 n:=C.dtv_length(env,input)
 if n<=0||n>jsworker.InputLimit{return empty}
 raw:=make([]byte,int(n))
 C.dtv_copy(env,input,n,unsafe.Pointer(&raw[0]))
 runtime.LockOSThread()
 defer runtime.UnlockOSThread()
 result,err:=jsworker.EvaluateWithBroker(context.Background(),raw,false,func(request string)(string,error){
  b:=[]byte(request)
  if len(b)==0||len(b)>16<<10{return "",errors.New("HTTP request size")}
  in:=C.dtv_result(env,unsafe.Pointer(&b[0]),C.jsize(len(b)))
  if C.dtv_null(in)!=0{return "",errors.New("HTTP request allocation")}
  defer C.dtv_delete(env,C.jobject(in))
  out:=C.dtv_fetch(env,owner,in)
  if C.dtv_null(out)!=0{return "",errors.New("HTTP bridge failed")}
  defer C.dtv_delete(env,C.jobject(out))
  n:=C.dtv_length(env,out)
  if n<=0||n>512<<10{return "",errors.New("HTTP reply size")}
  response:=make([]byte,int(n))
  C.dtv_copy(env,out,n,unsafe.Pointer(&response[0]))
  return string(response),nil
 })
 if err!=nil||len(result)==0{return empty}
 b:=[]byte(result)
 return C.dtv_result(env,unsafe.Pointer(&b[0]),C.jsize(len(b)))
}
