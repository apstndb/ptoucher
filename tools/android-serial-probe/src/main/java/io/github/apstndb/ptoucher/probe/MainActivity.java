package io.github.apstndb.ptoucher.probe;

import android.Manifest;
import android.annotation.SuppressLint;
import android.app.Activity;
import android.bluetooth.BluetoothAdapter;
import android.bluetooth.BluetoothDevice;
import android.bluetooth.BluetoothManager;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.view.View;
import android.widget.AdapterView;
import android.widget.ArrayAdapter;
import android.widget.Button;
import android.widget.EditText;
import android.widget.Spinner;
import android.widget.TextView;
import android.widget.Toast;

import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.concurrent.Executors;
import java.util.concurrent.ExecutorService;

public final class MainActivity extends Activity {
    private static final int NEARBY = 10;
    private static final ExecutorService WORKER = Executors.newSingleThreadExecutor();
    private static final Handler MAIN = new Handler(Looper.getMainLooper());

    // All state transitions run on the main thread. Keep a single pending
    // session across rotation without holding a destroyed activity.
    private static final class Session {
        MainActivity owner;
        boolean busy;
        String address;
        ProbeResult result;

        void start(BluetoothAdapter adapter, String mac, String name, String usb) {
            if (busy) return;
            address = mac;
            busy = true;
            result = null;
            owner.render();
            WORKER.execute(() -> {
                ProbeResult response = BrotherProbe.read(adapter, mac, name, usb);
                MAIN.post(() -> {
                    result = response;
                    busy = false;
                    if (owner != null) owner.render();
                });
            });
        }
    }

    private final List<BluetoothDevice> devices = new ArrayList<>();
    private Session session;
    private BluetoothAdapter adapter;
    private Spinner printers;
    private TextView hint, report, serial;
    private EditText usb;
    private Button refresh, settings, read, reveal;
    private int idleHint;
    private boolean denied;
    private boolean revealed;

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        setContentView(R.layout.main);
        session = (Session) getLastNonConfigurationInstance();
        if (session == null) session = new Session();
        session.owner = this;
        BluetoothManager manager = getSystemService(BluetoothManager.class);
        adapter = manager == null ? null : manager.getAdapter();
        printers = findViewById(R.id.printers);
        printers.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener() {
            @Override public void onItemSelected(AdapterView<?> parent, View item, int pos, long id) {
                if (session.result != null && pos >= 0 && pos < devices.size()
                        && !devices.get(pos).getAddress().equals(session.address)) {
                    session.result = null;
                    render();
                }
            }
            @Override public void onNothingSelected(AdapterView<?> parent) {}
        });
        hint = findViewById(R.id.hint);
        report = findViewById(R.id.report);
        serial = findViewById(R.id.serial);
        usb = findViewById(R.id.usb);
        refresh = findViewById(R.id.refresh);
        settings = findViewById(R.id.settings);
        read = findViewById(R.id.read);
        reveal = findViewById(R.id.reveal);
        refresh.setOnClickListener(v -> {
            if (!permitted()) {
                requestPermissions(new String[]{Manifest.permission.BLUETOOTH_CONNECT,
                        Manifest.permission.BLUETOOTH_SCAN}, NEARBY);
            } else reload();
        });
        settings.setOnClickListener(v -> startActivity(!permitted()
                ? new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + getPackageName()))
                : new Intent(Settings.ACTION_BLUETOOTH_SETTINGS)));
        read.setOnClickListener(v -> readSerial());
        reveal.setOnClickListener(v -> showSerial(!revealed));
        findViewById(R.id.copy).setOnClickListener(v -> {
            getSystemService(ClipboardManager.class).setPrimaryClip(
                    ClipData.newPlainText("ptoucher", report.getText()));
            if (Build.VERSION.SDK_INT < 33) Toast.makeText(this, R.string.copied, Toast.LENGTH_SHORT).show();
        });
    }

    @Override public Object onRetainNonConfigurationInstance() { return session; }
    @Override protected void onDestroy() {
        session.owner = null;
        super.onDestroy();
    }
    @Override protected void onResume() {
        super.onResume();
        reload();
    }
    @Override protected void onPause() {
        showSerial(false);
        super.onPause();
    }

    private boolean permitted() {
        return Build.VERSION.SDK_INT < 31 ||
                (checkSelfPermission(Manifest.permission.BLUETOOTH_CONNECT) == PackageManager.PERMISSION_GRANTED
                && checkSelfPermission(Manifest.permission.BLUETOOTH_SCAN) == PackageManager.PERMISSION_GRANTED);
    }

    @Override public void onRequestPermissionsResult(int code, String[] names, int[] grants) {
        super.onRequestPermissionsResult(code, names, grants);
        if (code == NEARBY) {
            denied = !permitted();
            reload();
        }
    }

    @SuppressLint("MissingPermission")
    private void reload() {
        devices.clear();
        List<String> labels = new ArrayList<>();
        int selected = 0;
        int message = R.string.none;
        refresh.setText(permitted() ? R.string.refresh : R.string.permission);
        settings.setText(permitted() ? R.string.settings : R.string.app_settings);
        try {
            if (adapter == null) message = R.string.unsupported;
            else if (!permitted()) message = denied ? R.string.denied : R.string.permission;
            else if (!adapter.isEnabled()) message = R.string.off;
            else {
                for (BluetoothDevice d : adapter.getBondedDevices()) {
                    String name = d.getName();
                    if (name != null && name.startsWith("PT-P910BT")) devices.add(d);
                }
                devices.sort(Comparator.comparing(BluetoothDevice::getAddress));
                for (BluetoothDevice d : devices) {
                    String address = d.getAddress();
                    if (address.equals(session.address)) selected = labels.size();
                    labels.add(d.getName() + "  ·  …" + address.substring(11));
                }
                if (!devices.isEmpty()) message = R.string.ready;
            }
        } catch (SecurityException ex) {
            devices.clear();
            labels.clear();
            message = R.string.denied;
        }
        ArrayAdapter<String> list = new ArrayAdapter<>(this, android.R.layout.simple_spinner_item, labels);
        list.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        printers.setAdapter(list);
        if (!devices.isEmpty()) printers.setSelection(selected);
        idleHint = message;
        render();
    }

    @SuppressLint("MissingPermission")
    private void readSerial() {
        int pos = printers.getSelectedItemPosition();
        if (session.busy || pos < 0 || pos >= devices.size()) return;
        String expected = usb.getText().toString().trim();
        if (!ProbeResult.validUsb(expected)) {
            usb.setError(getString(R.string.invalid_usb));
            return;
        }
        try {
            BluetoothDevice device = devices.get(pos);
            String name = permitted() ? device.getName() : null;
            if (name == null || !name.startsWith("PT-P910BT") || !adapter.isEnabled()
                    || device.getBondState() != BluetoothDevice.BOND_BONDED) {
                reload();
                return;
            }
            session.start(adapter, device.getAddress(), name, expected);
        } catch (SecurityException ex) {
            reload();
        }
    }

    private void render() {
        boolean ready = !session.busy && !devices.isEmpty();
        refresh.setEnabled(!session.busy && adapter != null);
        settings.setEnabled(!session.busy && adapter != null);
        printers.setVisibility(devices.isEmpty() ? View.GONE : View.VISIBLE);
        printers.setEnabled(ready);
        usb.setEnabled(!session.busy);
        read.setEnabled(ready);
        read.setAlpha(ready ? 1f : 0.45f);
        findViewById(R.id.bar).setVisibility(session.busy ? View.VISIBLE : View.GONE);
        hint.setText(session.busy ? R.string.progress : idleHint);
        View panel = findViewById(R.id.result);
        panel.setVisibility(session.result == null ? View.GONE : View.VISIBLE);
        showSerial(false);
        if (session.result != null) {
            report.setText(getString(R.string.details, Build.VERSION.SDK_INT, session.result.report));
            reveal.setVisibility(session.result.serial.isEmpty() ? View.GONE : View.VISIBLE);
            panel.post(() -> panel.requestRectangleOnScreen(new android.graphics.Rect(0, 0,
                    panel.getWidth(), panel.getHeight())));
        }
    }

    private void showSerial(boolean show) {
        revealed = show && session.result != null && !session.result.serial.isEmpty();
        serial.setText(revealed ? session.result.serial : "");
        serial.setVisibility(revealed ? View.VISIBLE : View.GONE);
        reveal.setText(revealed ? R.string.hide : R.string.show);
    }
}
