# Use with -f Makefile -f experiments/2026-12-22-usb-reload/sim.mk.
PIXEL_RELOAD_DIR := experiments/2026-12-22-usb-reload
.PHONY: reload-sim
reload-sim: pixel-a
	mkdir -p build/usb-reload
	$(PILLM) fixture pixel-a
	clang $(PIXEL_A_FLAGS) -I. -c $(PIXEL_RELOAD_DIR)/sim/reload.c -o build/usb-reload/sim.o
	$(PIXEL_A_LINK) build/usb-reload/sim.o -o build/usb-reload/sim.elf
	llvm-objcopy -O binary build/usb-reload/sim.elf build/usb-reload/sim.img
