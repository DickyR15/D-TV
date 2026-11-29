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
*/
import "C"
import (
 "context"
 "duanjuapp/native/jsworker"
 "unsafe"
)

//export Java_com_dickyr15_dtv_DtvJsWorkerService_nativeEvaluate
func Java_com_dickyr15_dtv_DtvJsWorkerService_nativeEvaluate(env *C.JNIEnv, _ C.jobject, input C.jbyteArray) C.jbyteArray {
 var empty C.jbyteArray
 n:=C.dtv_length(env,input)
 if n<=0||n>jsworker.InputLimit{return empty}
 raw:=make([]byte,int(n))
 C.dtv_copy(env,input,n,unsafe.Pointer(&raw[0]))
 result,err:=jsworker.Evaluate(context.Background(),raw,false)
 if err!=nil||len(result)==0{return empty}
 b:=[]byte(result)
 return C.dtv_result(env,unsafe.Pointer(&b[0]),C.jsize(len(b)))
}
