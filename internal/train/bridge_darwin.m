//go:build darwin && cgo && metal

#import <Foundation/Foundation.h>
#import <Metal/Metal.h>
#include "bridge.h"

@interface TrainingDevice : NSObject
@property(nonatomic, strong) id<MTLDevice> device;
@property(nonatomic, strong) id<MTLCommandQueue> queue;
@property(nonatomic, strong) id<MTLBuffer> buffer;
@property(nonatomic, strong) NSMutableDictionary *pipelines;
@end
@implementation TrainingDevice
@end

static void fail(char *message, NSString *reason) {
    snprintf(message, 2048, "%s", reason.UTF8String ?: "Metal error");
}

void *metalOpen(const char *source, char *message) {
    @autoreleasepool {
        TrainingDevice *gpu = [TrainingDevice new];
        gpu.device = MTLCreateSystemDefaultDevice();
        gpu.queue = [gpu.device newCommandQueue];
        if (!gpu.queue) {
            fail(message, @"Metal device or queue unavailable");
            return NULL;
        }
        NSError *error = nil;
        MTLCompileOptions *options = [MTLCompileOptions new];
#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 150000
        if (@available(macOS 15.0, *)) {
            options.mathMode = MTLMathModeSafe;
            options.mathFloatingPointFunctions = MTLMathFloatingPointFunctionsPrecise;
        } else
#endif
        {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
            options.fastMathEnabled = NO;
#pragma clang diagnostic pop
        }
        id<MTLLibrary> lib = [gpu.device newLibraryWithSource:@(source) options:options error:&error];
        if (!lib) {
            fail(message, error.localizedDescription);
            return NULL;
        }
        gpu.pipelines = [NSMutableDictionary new];
        for (NSString *name in lib.functionNames) {
            id<MTLFunction> fn = [lib newFunctionWithName:name];
            id<MTLComputePipelineState> pipeline = [gpu.device newComputePipelineStateWithFunction:fn error:&error];
            if (!pipeline) {
                fail(message, error.localizedDescription);
                return NULL;
            }
            gpu.pipelines[name] = pipeline;
        }
        return (__bridge_retained void *)gpu;
    }
}

float *metalAllocate(void *handle, size_t bytes, char *message) {
    @autoreleasepool {
        TrainingDevice *gpu = (__bridge TrainingDevice *)handle;
        gpu.buffer = nil;
        if (bytes <= gpu.device.maxBufferLength)
            gpu.buffer = [gpu.device newBufferWithLength:bytes options:MTLResourceStorageModeShared];
        if (!gpu.buffer) fail(message, @"Metal buffer allocation failed, reduce --batch or --tokens");
        return gpu.buffer.contents;
    }
}

int metalRun(void *handle, const Instruction *ops, size_t count, char *message) {
    @autoreleasepool {
        TrainingDevice *gpu = (__bridge TrainingDevice *)handle;
        id<MTLCommandBuffer> cmd = [gpu.queue commandBuffer];
        id<MTLComputeCommandEncoder> enc = [cmd computeCommandEncoder];
        [enc setBuffer:gpu.buffer offset:0 atIndex:0];
        for (size_t i = 0; i < count; i++) {
            const Instruction *op = ops+i;
            id<MTLComputePipelineState> p = gpu.pipelines[[NSString stringWithUTF8String:op->name]];
            if (!p) {
                [enc endEncoding];
                fail(message, @"Unknown training kernel");
                return 0;
            }
            [enc setComputePipelineState:p];
            [enc setBytes:op->args length:sizeof(op->args) atIndex:1];
            [enc dispatchThreads:MTLSizeMake(op->threads,1,1)
                threadsPerThreadgroup:MTLSizeMake(MIN(256,p.maxTotalThreadsPerThreadgroup),1,1)];
        }
        [enc endEncoding];
        [cmd commit];
        [cmd waitUntilCompleted];
        if (cmd.status != MTLCommandBufferStatusCompleted) {
            fail(message, cmd.error.localizedDescription);
            return 0;
        }
        return 1;
    }
}

void metalClose(void *handle) {
    @autoreleasepool { CFBridgingRelease(handle); }
}
