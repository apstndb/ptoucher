#include <stdbool.h>
#include <stdint.h>
#include <stddef.h>

typedef struct {
    uint64_t transfer, completionWait, readyWait;
    bool confirmed;
} PTPageTiming;

int ptOpen(const char *address, const char *model, void **session, void *reply);
int ptSerial(void *session, void *out);
void ptClose(void *session);
int ptSend(void *session, void *reply, uint8_t *job, size_t length,
           const uint32_t *ends, int copies, bool moreGroups, PTPageTiming *samples);
