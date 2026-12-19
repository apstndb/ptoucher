#import <Foundation/Foundation.h>
#import <CoreBluetooth/CoreBluetooth.h>
#import <IOBluetooth/IOBluetooth.h>

static BOOL target(NSString *name) {
    return name && [name localizedCaseInsensitiveContainsString:@"P910BT"];
}

@interface PTScan : NSObject<CBCentralManagerDelegate,IOBluetoothDeviceInquiryDelegate> {
@public
    BOOL complete, failed;
    NSMutableSet *seen, *bleSeen;
}
@end
@implementation PTScan
- (void)centralManagerDidUpdateState:(CBCentralManager *)manager {
    if (manager.state == CBManagerStatePoweredOn)
        [manager scanForPeripheralsWithServices:nil options:nil];
    else
        fprintf(stderr,"BLE state %ld (5 = powered on, 3 = unauthorized)\n",(long)manager.state);
}
- (void)centralManager:(CBCentralManager *)central didDiscoverPeripheral:(CBPeripheral *)p
     advertisementData:(NSDictionary *)ad RSSI:(NSNumber *)rssi {
    [bleSeen addObject:p.identifier];
    NSString *local = ad[CBAdvertisementDataLocalNameKey];
    NSData *manufacturer = ad[CBAdvertisementDataManufacturerDataKey];
    // Bluetooth SIG company identifier 0x0755 is shared by Brother products.
    BOOL brother = manufacturer.length >= 2 && !memcmp(manufacturer.bytes, "\x55\x07", 2);
    if ([seen containsObject:p.identifier]) return;
    if (!target(local) && !target(p.name)) {
        if (brother) fprintf(stderr, "BLE Brother candidate (model unknown) RSSI=%d\n", rssi.intValue);
        return;
    }
    [seen addObject:p.identifier];
    printf("BLE %s %s RSSI=%d\n",p.identifier.UUIDString.UTF8String,(target(local)?local:p.name).UTF8String,rssi.intValue);
}
- (void)report:(IOBluetoothDevice *)d {
    if ((!target(d.name) && ![d.name localizedCaseInsensitiveContainsString:@"P950NW"]) || !d.addressString || [seen containsObject:d.addressString]) return;
    [seen addObject:d.addressString];
    printf("Classic %s %s paired=%s\n",d.addressString.UTF8String,d.name.UTF8String,d.isPaired?"yes":"no");
}
- (void)deviceInquiryStarted:(IOBluetoothDeviceInquiry *)q {
    fprintf(stderr, "Classic inquiry started\n");
}
- (void)deviceInquiryComplete:(IOBluetoothDeviceInquiry *)q error:(IOReturn)e aborted:(BOOL)a {
    complete=YES;
    if(e || a){failed=YES; fprintf(stderr,"Classic inquiry error 0x%x aborted=%d\n",e,a);}
}
@end

int scan(int includeBLE) {
    @autoreleasepool {
        PTScan *s=[PTScan new];
        s->seen=[NSMutableSet set];
        s->bleSeen=[NSMutableSet set];
        for(IOBluetoothDevice *d in [IOBluetoothDevice pairedDevices]) [s report:d];
        IOBluetoothDeviceInquiry *q=[IOBluetoothDeviceInquiry inquiryWithDelegate:s];
        // DESIGN.md: bound the wait even when macOS accepts the inquiry
        // but never delivers the start callback.
        q.inquiryLength=10;
        q.updateNewDeviceNames=YES;
        IOReturn e=[q start];
        if(e || !q) fprintf(stderr,"Classic start failed: 0x%x\n",e);
        NSDate *start=[NSDate date];
        while(!e && !s->complete && -start.timeIntervalSinceNow < 22)
            [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]];
        if (!s->complete && !e) {
            s->failed = YES;
            fprintf(stderr,"Classic inquiry timed out\n");
            [q stop];
        }
        for(IOBluetoothDevice *d in q.foundDevices) [s report:d];
        fflush(stdout);
        BOOL bleFailed = NO;
        printf("Classic discovered=%lu P-touch matches (including paired)=%lu\n",
            (unsigned long)q.foundDevices.count, (unsigned long)s->seen.count);
        fflush(stdout);
        if (includeBLE) {
            fprintf(stderr, "BLE diagnostics only. Use a Classic address for printing.\n");
            CBCentralManager *m=[[CBCentralManager alloc] initWithDelegate:s queue:nil];
            [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:10]];
            if(m.isScanning) [m stopScan];
            printf("BLE discovered=%lu\n", (unsigned long)s->bleSeen.count);
            fflush(stdout);
            bleFailed = m.state != CBManagerStatePoweredOn;
            [m setDelegate:nil];
            [m release];
        }
        [q setDelegate:nil];
        BOOL failed = e || !s->complete || s->failed || bleFailed;
        [s release];
        return failed;
    }
}

// Enumerate paired addresses without inquiry or writing to MCP stdout.
char *pairedAddresses(const char *model) {
    @autoreleasepool {
        NSMutableArray *addresses = [NSMutableArray array];
        for (IOBluetoothDevice *device in [IOBluetoothDevice pairedDevices]) {
            if ([device.name localizedCaseInsensitiveContainsString:[NSString stringWithUTF8String:model]] && device.addressString)
                [addresses addObject:device.addressString];
        }
        return strdup([addresses componentsJoinedByString:@" "].UTF8String);
    }
}
