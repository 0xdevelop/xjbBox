#ifndef XJB_H // 包含保护开始
#define XJB_H

#ifdef __cplusplus // 如果是 C++ 编译环境
extern "C" {       // 开始 extern "C" 块
#endif

#include <stdlib.h>
#include <stdio.h>
#include <string.h>
const char *XJB_getVerison();

char *XJB_MD5(char *inputStr);

int XJB_encryptionStr(const char *inputStr,char *outputStr,const char *keyString);
int XJB_decryptionStr(const char *inputStr,char *outputStr,const char *keyString);

int xjb_enc(const char *inputStr, char **outputStr, char *keyString);
int xjb_dec(const char *inputStr, char **outputStr, char *keyString);

int fatal_enc(const char *inputStr, char **outputStr, char *keyString);
int fatal_dec(const char *inputStr, char **outputStr, char *keyString);

void scrypt_1024_1_1_256(const char *input, char *output);
void scrypt_1024_1_1_256_sp(const char *input, char *output, char *scratchpad);
extern const int scrypt_scratchpad_size;
#ifdef __cplusplus // 如果是 C++ 编译环境
} // 结束 extern "C" 块
#endif

#endif // XJB_H  // 包含保护结束
