/* M0-09: independent C ABI reference, including binary inputs containing NUL. */
#include <stdio.h>
#include <stdlib.h>
#include "libinjection.h"

int main(int argc, char **argv)
{
    unsigned char data[1048576];
    size_t size;
    char fingerprint[8];
    FILE *input;
    if (argc != 2 || (input = fopen(argv[1], "rb")) == NULL) return 2;
    size = fread(data, 1, sizeof(data), input);
    if (ferror(input) || !feof(input)) { fclose(input); return 3; }
    if (fclose(input) != 0) return 4;
    printf("%d %d\n", libinjection_sqli((const char *)data, size, fingerprint),
           libinjection_xss((const char *)data, size));
    return 0;
}
