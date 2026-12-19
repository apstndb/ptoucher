#import <Foundation/Foundation.h>
#import <IOBluetooth/IOBluetooth.h>

#include <time.h>
#include "timing_darwin.h"

@interface PTReceiver : NSObject<IOBluetoothRFCOMMChannelDelegate> {
@public
    IOBluetoothRFCOMMChannel *link;
    uint8_t frame[32], completion[32], header[6];
    size_t count;
    uint8_t serial[14];
    size_t serialCount;
    BOOL identifying;
    uint64_t completedAt, readyAt;
    BOOL closed, printing, terminal, completed, more;
}
@end

@implementation PTReceiver
- (void)rfcommChannelData:(IOBluetoothRFCOMMChannel *)channel data:(void *)bytes length:(size_t)n {
    if (identifying) {
        if (n > sizeof(serial) - serialCount) {
            serialCount = sizeof(serial) + 1;
            identifying = NO;
            return;
        }
        memcpy(serial + serialCount, bytes, n);
        serialCount += n;
        return;
    }
    while (n && !terminal) {
        size_t take = MIN(n, sizeof(frame) - count);
        memcpy(frame + count, bytes, take);
        count += take;
        bytes = (uint8_t *)bytes + take;
        n -= take;
        if (count == sizeof(frame)) {
            // Record notification arrival before the run loop returns to the sender.
            if (printing && frame[18] == 1) {
                completedAt = clock_gettime_nsec_np(CLOCK_MONOTONIC);
                // A later receive-phase frame must not replace the completion reply.
                memcpy(completion, frame, sizeof(completion));
            }
            if (printing && completed && frame[18] == 6 && frame[19] == 0)
                readyAt = clock_gettime_nsec_np(CLOCK_MONOTONIC);
            if (printing) fprintf(stderr, "status=%02x phase=%02x errors=%02x/%02x/%02x\n",
                                  frame[18], frame[19], frame[7], frame[8], frame[9]);
            if (printing && frame[18] == 5) {
                static const char *events[] = {"unavailable", "cover-open", "cover-closed", "cooling-started", "cooling-finished"};
                fprintf(stderr, "notification=%s (%02x)\n", frame[22] < 5 ? events[frame[22]] : "unknown", frame[22]);
            }
            // Phase notifications and completion can share an RFCOMM packet.
            terminal = !printing || memcmp(frame, header, 6) ||
                       frame[7] || frame[8] || frame[9] ||
                       (frame[18] != 5 && frame[18] != 6);
            // Brother section 5.4 requires waiting for the receive phase
            // after completion before sending the next page.
            if (printing && more && !memcmp(frame, header, 6) &&
                !frame[7] && !frame[8] && !frame[9]) {
                if (frame[18] == 1) {
                    completed = YES;
                    terminal = NO;
                } else if (completed && frame[18] == 6 && frame[19] == 0) {
                    terminal = YES;
                }
            }
            if (!terminal) count = 0;
        }
    }
}
- (void)rfcommChannelClosed:(IOBluetoothRFCOMMChannel *)channel {
    closed = YES;
}
@end

// The Go caller stays on the main thread and closes this session even on
// rendering errors. The session owns only Objective-C objects between calls.
void ptClose(void *session) {
    @autoreleasepool {
        PTReceiver *receiver = session;
        [receiver->link setDelegate:nil];
        [receiver->link closeChannel];
        [receiver->link release];
        [receiver release];
        // See DESIGN.md. Immediate USB status after RFCOMM close can time
        // out. The Go caller still holds the session locks here, including
        // when ptOpen closes a channel after a failed status exchange.
        [NSThread sleepForTimeInterval:2.0];
    }
}

int ptOpen(const char *address, const char *model, void **session, void *out) {
    @autoreleasepool {
        IOBluetoothDevice *device = [IOBluetoothDevice deviceWithAddressString:
            [NSString stringWithUTF8String:address]];
        if (!device.name || ![device.name localizedCaseInsensitiveContainsString:[NSString stringWithUTF8String:model]]) return 1;
        // See DESIGN.md. Use the system SDP record and synchronous open.
        IOBluetoothSDPServiceRecord *service = [device getServiceRecordForUUID:
            [IOBluetoothSDPUUID uuid16:0x1101]];
        BluetoothRFCOMMChannelID number = 0;
        if (!service || [service getRFCOMMChannelID:&number] || !number) return 2;
        PTReceiver *receiver = [[PTReceiver new] autorelease];
        IOBluetoothRFCOMMChannel *channel = nil;
        IOReturn e = [device openRFCOMMChannelSync:&channel withChannelID:number delegate:receiver];
        if (e || !channel.isOpen) {
            fprintf(stderr, "RFCOMM channel %u: 0x%x\n", number, e);
            if (!e) {
                [channel setDelegate:nil];
                [channel release];
            }
            return 3;
        }
        uint8_t request[] = {0x1b, 0x69, 0x53};
        e = [channel writeSync:request length:3];
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:10];
        while (!e && !receiver->closed && receiver->count < 32 && deadline.timeIntervalSinceNow > 0)
            [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
        int result = e ? 4 : (!receiver->terminal ? 5 : 0);
        // openRFCOMMChannelSync returns a retained channel.
        receiver->link = channel;
        *session = [receiver retain];
        if (result) {
            ptClose(*session);
            *session = NULL;
        } else {
            // Go verifies the model before the first send. Pin every subsequent frame.
            memcpy(receiver->header, receiver->frame, 6);
            memcpy(out, receiver->frame, 32);
        }
        return result;
    }
}

// PT-P910BT only. See DESIGN.md for the SDK trace. Keep this short
// response separate from the normal 32-byte status and completion parser.
int ptSerial(void *session, void *out) {
    @autoreleasepool {
        PTReceiver *r = session;
        uint8_t request[] = {0x1b, 0x69, 0x11, 0x49, 0x53, 0, 0, 0};
        r->identifying = YES;
        IOReturn err = [r->link writeSync:request length:sizeof(request)];
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:6];
        while (!err && !r->closed && r->serialCount < sizeof(r->serial) && deadline.timeIntervalSinceNow > 0)
            [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
        r->identifying = NO;
        if (err || r->closed || r->serialCount != sizeof(r->serial)) return 1;
        memcpy(out, r->serial, sizeof(r->serial));
        return 0;
    }
}

int ptSend(void *session, void *out, uint8_t *job, size_t length,
           const uint32_t *ends, int copies, bool moreGroups, PTPageTiming *samples) {
    if (!length || !ends || !samples || copies < 1 || ends[copies-1] != length) return 7;
    for (int i = 0; i < copies; i++) {
        if (ends[i] <= (i ? ends[i-1] : 0)) return 7;
    }
    @autoreleasepool {
        PTReceiver *receiver = session;
        IOBluetoothRFCOMMChannel *channel = receiver->link;
        if (receiver->closed || !channel.isOpen) return 6;
        uint8_t *f = receiver->frame;
        int result = 0;
        size_t mtu = [channel getMTU];
        for (int page = 0; page < copies; page++) {
            size_t remaining = ends[page] - (page ? ends[page-1] : 0);
            receiver->count = 0;
            receiver->terminal = receiver->completed = NO;
            receiver->printing = YES;
            receiver->more = page + 1 < copies || moreGroups;
            receiver->completedAt = receiver->readyAt = 0;
            uint64_t start = clock_gettime_nsec_np(CLOCK_MONOTONIC);
            while (remaining && mtu && !receiver->closed && !receiver->terminal) {
                UInt16 chunk = MIN(remaining, mtu);
                if ([channel writeSync:job length:chunk]) break;
                job += chunk;
                remaining -= chunk;
            }
            uint64_t sent = clock_gettime_nsec_np(CLOCK_MONOTONIC);
            NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:30];
            while (!remaining && !receiver->closed && !receiver->terminal && deadline.timeIntervalSinceNow > 0)
                [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
            if (remaining) result = 7;
            else if (!receiver->terminal || memcmp(f, receiver->header, 6) ||
                     f[7] || f[8] || f[9] ||
                     (receiver->more ? (!receiver->completed || f[18] != 6 || f[19]) : f[18] != 1))
                result = 8;
            if (result) break;
            samples[page].confirmed = true;
            samples[page].transfer = sent - start;
            // A delegate can run inside writeSync. Count only time after it returns.
            uint64_t done = MAX(sent, receiver->completedAt);
            samples[page].completionWait = done - sent;
            samples[page].readyWait = MAX(done, receiver->readyAt) - done;
            fprintf(stderr, "completed %d/%d\n", page + 1, copies);
        }
        if (!result) memcpy(out, receiver->completion, 32);
        else if (receiver->count == 32) memcpy(out, f, 32);
        return result;
    }
}
