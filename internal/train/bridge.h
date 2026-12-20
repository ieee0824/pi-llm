#include <stdint.h>
#include <stdlib.h>

typedef struct {
    char name[16];
    uint32_t threads, args[20];
} Instruction;

void *metalOpen(const char *source, char *error);
float *metalAllocate(void *handle, size_t bytes, char *error);
int metalRun(void *handle, const Instruction *ops, size_t count, char *error);
void metalClose(void *handle);
