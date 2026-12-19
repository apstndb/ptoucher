package io.github.apstndb.ptoucher.probe;

import android.bluetooth.BluetoothAdapter;

import com.brother.sdk.lmprinter.Channel;
import com.brother.sdk.lmprinter.OpenChannelError;
import com.brother.sdk.lmprinter.PrinterDriver;
import com.brother.sdk.lmprinter.PrinterDriverGenerateResult;
import com.brother.sdk.lmprinter.PrinterDriverGenerator;
import com.brother.sdk.lmprinter.RequestPrinterInfoErrorCode;
import com.brother.sdk.lmprinter.RequestPrinterInfoResult;

final class BrotherProbe {
    static ProbeResult read(BluetoothAdapter adapter, String address, String name, String usb) {
        String stage = "openChannel";
        try {
            Channel channel = Channel.newBluetoothChannel(address, adapter);
            PrinterDriverGenerateResult opened = PrinterDriverGenerator.openChannel(channel);
            OpenChannelError.ErrorCode error = opened.getError().getCode();
            if (error != OpenChannelError.ErrorCode.NoError) {
                return ProbeResult.failure(stage, error.name());
            }
            PrinterDriver driver = opened.getDriver();
            if (driver == null) return ProbeResult.failure(stage, "No driver");
            stage = "requestSerialNumber";
            try {
                RequestPrinterInfoResult<String> result = driver.requestSerialNumber();
                RequestPrinterInfoErrorCode code = result.getError().getCode();
                if (code != RequestPrinterInfoErrorCode.NoError) {
                    return ProbeResult.failure(stage, code.name());
                }
                return ProbeResult.success(result.getPrinterInfo(), usb, name);
            } finally {
                String previous = stage;
                stage = "closeChannel";
                driver.closeChannel();
                stage = previous;
            }
        } catch (RuntimeException | LinkageError e) {
            // Exception messages and SDK logs may include device identifiers.
            return ProbeResult.failure(stage, e.getClass().getSimpleName());
        }
    }
}
