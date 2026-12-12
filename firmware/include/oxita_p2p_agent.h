#ifndef OXITA_P2P_AGENT_H
#define OXITA_P2P_AGENT_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#define OXITA_P2P_AGENT_ABI_VERSION 1u
#define OXITA_P2P_MAX_SIGNAL_BYTES (64u * 1024u)

typedef struct oxita_p2p_agent oxita_p2p_agent;
typedef enum { OXITA_P2P_CODEC_H264=1, OXITA_P2P_CODEC_H265=2 } oxita_p2p_video_codec;
typedef enum { OXITA_P2P_AUDIO_NONE=0, OXITA_P2P_AUDIO_OPUS=1, OXITA_P2P_AUDIO_G711U=2, OXITA_P2P_AUDIO_G711A=3, OXITA_P2P_AUDIO_G722=4 } oxita_p2p_audio_codec;

typedef struct {
 const uint8_t *data; size_t length; uint32_t timestamp; uint16_t sequence_number; uint32_t ssrc; uint8_t payload_type; uint8_t marker;
} oxita_p2p_rtp_packet;
typedef void (*oxita_p2p_rtp_callback)(void *callback_context,const oxita_p2p_rtp_packet *packet);

/* Platform operations must be implemented using the target SoC/SDK. */
typedef struct {
 uint32_t abi_version; void *platform_context;
 int (*secure_store_read)(void *,const char *,uint8_t *,size_t *);
 int (*secure_store_write)(void *,const char *,const uint8_t *,size_t);
 int (*tls_websocket_connect)(void *,const char *,const char *,const uint8_t *,size_t);
 int (*tls_websocket_send)(void *,const uint8_t *,size_t);
 int (*tls_websocket_receive)(void *,uint8_t *,size_t *,uint32_t);
 int (*encoder_subscribe)(void *,oxita_p2p_video_codec,oxita_p2p_audio_codec,oxita_p2p_rtp_callback,void *);
 void (*encoder_unsubscribe)(void *);
 uint64_t (*monotonic_time_ms)(void *);
 int (*random_bytes)(void *,uint8_t *,size_t);
} oxita_p2p_platform_ops;

/* API contract only: implementation is supplied by a hardware-specific port. */
int oxita_p2p_agent_create(oxita_p2p_agent **,const oxita_p2p_platform_ops *,const char *,const char *);
int oxita_p2p_agent_start(oxita_p2p_agent *);
void oxita_p2p_agent_stop(oxita_p2p_agent *);
void oxita_p2p_agent_destroy(oxita_p2p_agent *);

#ifdef __cplusplus
}
#endif
#endif
