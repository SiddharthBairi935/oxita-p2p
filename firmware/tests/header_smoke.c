#include "../include/oxita_p2p_agent.h"
static int secure_read(void *ctx,const char *key,uint8_t *out,size_t *len){(void)ctx;(void)key;(void)out;(void)len;return 0;}
int main(void){oxita_p2p_platform_ops ops={0};ops.abi_version=OXITA_P2P_AGENT_ABI_VERSION;ops.secure_store_read=secure_read;return (int)ops.abi_version;}
