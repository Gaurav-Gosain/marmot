// vulkan.c: kernels of package gpu on Linux GPUs through Vulkan, loaded at
// run time.
//
// Nothing links against Vulkan: the first call dlopens libvulkan.so.1 and
// resolves the entry points through vkGetInstanceProcAddr and
// vkGetDeviceProcAddr. The declarations below are the few Vulkan 1.3 types
// used here, copied unchanged from vulkan_core.h (the layout is the
// platform ABI), so the build needs no Vulkan headers. MARMOT_GPU=0 turns
// the device off. MARMOT_GPU_VULKAN_DEVICE=N picks physical device N in the
// loader's order; by default the first discrete GPU, else the first device.
//
// The kernels are SPIR-V 1.4 modules (marmot gen writes them from the
// kernel IR, internal/mgo/spirv_kir.go). They need Vulkan 1.3: float
// controls (SignedZeroInfNanPreserve and RoundingModeRTE for 32-bit
// floats) and shaderZeroInitializeWorkgroupMemory (shared variables start
// at zero). A device without them is not used. The block size is
// specialization constants 0, 1 and 2, so a pipeline is per block size.
//
// Buffers are host-visible, host-coherent memory mapped once, so a copy in
// or out is a memcpy into the mapping. Callers serialize rt_vk_launch: one
// command buffer, one fence and one queue serve every launch.

#include "../src/internal.h"

#if defined(__linux__) && UINTPTR_MAX == 0xffffffffffffffffu

#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

// ---- Vulkan declarations (vulkan_core.h) ----

typedef uint32_t VkFlags;
typedef uint32_t VkBool32;
typedef uint64_t VkDeviceSize;
typedef int32_t VkResult;
typedef int32_t VkStructureType;
typedef int32_t VkPhysicalDeviceType;
typedef int32_t VkShaderFloatControlsIndependence;
typedef int32_t VkSharingMode;
typedef int32_t VkDescriptorType;
typedef int32_t VkCommandBufferLevel;
typedef int32_t VkShaderStageFlagBits;
typedef VkFlags VkInstanceCreateFlags, VkSampleCountFlags, VkQueueFlags,
    VkDeviceCreateFlags, VkDeviceQueueCreateFlags, VkMemoryPropertyFlags,
    VkMemoryHeapFlags, VkBufferCreateFlags, VkBufferUsageFlags,
    VkShaderModuleCreateFlags, VkDescriptorSetLayoutCreateFlags,
    VkShaderStageFlags, VkPipelineLayoutCreateFlags,
    VkPipelineShaderStageCreateFlags, VkPipelineCreateFlags,
    VkDescriptorPoolCreateFlags, VkCommandPoolCreateFlags,
    VkCommandBufferUsageFlags, VkAccessFlags, VkPipelineStageFlags,
    VkFenceCreateFlags;
typedef struct VkInstance_T *VkInstance;
typedef struct VkPhysicalDevice_T *VkPhysicalDevice;
typedef struct VkDevice_T *VkDevice;
typedef struct VkQueue_T *VkQueue;
typedef struct VkCommandBuffer_T *VkCommandBuffer;
typedef struct VkBuffer_T *VkBuffer;
typedef struct VkBufferView_T *VkBufferView;
typedef struct VkDeviceMemory_T *VkDeviceMemory;
typedef struct VkShaderModule_T *VkShaderModule;
typedef struct VkPipeline_T *VkPipeline;
typedef struct VkPipelineLayout_T *VkPipelineLayout;
typedef struct VkDescriptorSetLayout_T *VkDescriptorSetLayout;
typedef struct VkDescriptorPool_T *VkDescriptorPool;
typedef struct VkDescriptorSet_T *VkDescriptorSet;
typedef struct VkCommandPool_T *VkCommandPool;
typedef struct VkFence_T *VkFence;
typedef struct VkSemaphore_T *VkSemaphore;
typedef struct VkSampler_T *VkSampler;
typedef struct VkPipelineCache_T *VkPipelineCache;
typedef struct VkDescriptorImageInfo VkDescriptorImageInfo;
typedef struct VkCommandBufferInheritanceInfo VkCommandBufferInheritanceInfo;
typedef struct VkAllocationCallbacks VkAllocationCallbacks;
typedef void (*PFN_vkVoidFunction)(void);
#define VK_MAX_PHYSICAL_DEVICE_NAME_SIZE 256
#define VK_UUID_SIZE 16
#define VK_MAX_MEMORY_TYPES 32
#define VK_MAX_MEMORY_HEAPS 16

typedef struct VkApplicationInfo {
    VkStructureType    sType;
    const void*        pNext;
    const char*        pApplicationName;
    uint32_t           applicationVersion;
    const char*        pEngineName;
    uint32_t           engineVersion;
    uint32_t           apiVersion;
} VkApplicationInfo;

typedef struct VkInstanceCreateInfo {
    VkStructureType             sType;
    const void*                 pNext;
    VkInstanceCreateFlags       flags;
    const VkApplicationInfo*    pApplicationInfo;
    uint32_t                    enabledLayerCount;
    const char* const*          ppEnabledLayerNames;
    uint32_t                    enabledExtensionCount;
    const char* const*          ppEnabledExtensionNames;
} VkInstanceCreateInfo;

typedef struct VkPhysicalDeviceLimits {
    uint32_t              maxImageDimension1D;
    uint32_t              maxImageDimension2D;
    uint32_t              maxImageDimension3D;
    uint32_t              maxImageDimensionCube;
    uint32_t              maxImageArrayLayers;
    uint32_t              maxTexelBufferElements;
    uint32_t              maxUniformBufferRange;
    uint32_t              maxStorageBufferRange;
    uint32_t              maxPushConstantsSize;
    uint32_t              maxMemoryAllocationCount;
    uint32_t              maxSamplerAllocationCount;
    VkDeviceSize          bufferImageGranularity;
    VkDeviceSize          sparseAddressSpaceSize;
    uint32_t              maxBoundDescriptorSets;
    uint32_t              maxPerStageDescriptorSamplers;
    uint32_t              maxPerStageDescriptorUniformBuffers;
    uint32_t              maxPerStageDescriptorStorageBuffers;
    uint32_t              maxPerStageDescriptorSampledImages;
    uint32_t              maxPerStageDescriptorStorageImages;
    uint32_t              maxPerStageDescriptorInputAttachments;
    uint32_t              maxPerStageResources;
    uint32_t              maxDescriptorSetSamplers;
    uint32_t              maxDescriptorSetUniformBuffers;
    uint32_t              maxDescriptorSetUniformBuffersDynamic;
    uint32_t              maxDescriptorSetStorageBuffers;
    uint32_t              maxDescriptorSetStorageBuffersDynamic;
    uint32_t              maxDescriptorSetSampledImages;
    uint32_t              maxDescriptorSetStorageImages;
    uint32_t              maxDescriptorSetInputAttachments;
    uint32_t              maxVertexInputAttributes;
    uint32_t              maxVertexInputBindings;
    uint32_t              maxVertexInputAttributeOffset;
    uint32_t              maxVertexInputBindingStride;
    uint32_t              maxVertexOutputComponents;
    uint32_t              maxTessellationGenerationLevel;
    uint32_t              maxTessellationPatchSize;
    uint32_t              maxTessellationControlPerVertexInputComponents;
    uint32_t              maxTessellationControlPerVertexOutputComponents;
    uint32_t              maxTessellationControlPerPatchOutputComponents;
    uint32_t              maxTessellationControlTotalOutputComponents;
    uint32_t              maxTessellationEvaluationInputComponents;
    uint32_t              maxTessellationEvaluationOutputComponents;
    uint32_t              maxGeometryShaderInvocations;
    uint32_t              maxGeometryInputComponents;
    uint32_t              maxGeometryOutputComponents;
    uint32_t              maxGeometryOutputVertices;
    uint32_t              maxGeometryTotalOutputComponents;
    uint32_t              maxFragmentInputComponents;
    uint32_t              maxFragmentOutputAttachments;
    uint32_t              maxFragmentDualSrcAttachments;
    uint32_t              maxFragmentCombinedOutputResources;
    uint32_t              maxComputeSharedMemorySize;
    uint32_t              maxComputeWorkGroupCount[3];
    uint32_t              maxComputeWorkGroupInvocations;
    uint32_t              maxComputeWorkGroupSize[3];
    uint32_t              subPixelPrecisionBits;
    uint32_t              subTexelPrecisionBits;
    uint32_t              mipmapPrecisionBits;
    uint32_t              maxDrawIndexedIndexValue;
    uint32_t              maxDrawIndirectCount;
    float                 maxSamplerLodBias;
    float                 maxSamplerAnisotropy;
    uint32_t              maxViewports;
    uint32_t              maxViewportDimensions[2];
    float                 viewportBoundsRange[2];
    uint32_t              viewportSubPixelBits;
    size_t                minMemoryMapAlignment;
    VkDeviceSize          minTexelBufferOffsetAlignment;
    VkDeviceSize          minUniformBufferOffsetAlignment;
    VkDeviceSize          minStorageBufferOffsetAlignment;
    int32_t               minTexelOffset;
    uint32_t              maxTexelOffset;
    int32_t               minTexelGatherOffset;
    uint32_t              maxTexelGatherOffset;
    float                 minInterpolationOffset;
    float                 maxInterpolationOffset;
    uint32_t              subPixelInterpolationOffsetBits;
    uint32_t              maxFramebufferWidth;
    uint32_t              maxFramebufferHeight;
    uint32_t              maxFramebufferLayers;
    VkSampleCountFlags    framebufferColorSampleCounts;
    VkSampleCountFlags    framebufferDepthSampleCounts;
    VkSampleCountFlags    framebufferStencilSampleCounts;
    VkSampleCountFlags    framebufferNoAttachmentsSampleCounts;
    uint32_t              maxColorAttachments;
    VkSampleCountFlags    sampledImageColorSampleCounts;
    VkSampleCountFlags    sampledImageIntegerSampleCounts;
    VkSampleCountFlags    sampledImageDepthSampleCounts;
    VkSampleCountFlags    sampledImageStencilSampleCounts;
    VkSampleCountFlags    storageImageSampleCounts;
    uint32_t              maxSampleMaskWords;
    VkBool32              timestampComputeAndGraphics;
    float                 timestampPeriod;
    uint32_t              maxClipDistances;
    uint32_t              maxCullDistances;
    uint32_t              maxCombinedClipAndCullDistances;
    uint32_t              discreteQueuePriorities;
    float                 pointSizeRange[2];
    float                 lineWidthRange[2];
    float                 pointSizeGranularity;
    float                 lineWidthGranularity;
    VkBool32              strictLines;
    VkBool32              standardSampleLocations;
    VkDeviceSize          optimalBufferCopyOffsetAlignment;
    VkDeviceSize          optimalBufferCopyRowPitchAlignment;
    VkDeviceSize          nonCoherentAtomSize;
} VkPhysicalDeviceLimits;

typedef struct VkPhysicalDeviceSparseProperties {
    VkBool32    residencyStandard2DBlockShape;
    VkBool32    residencyStandard2DMultisampleBlockShape;
    VkBool32    residencyStandard3DBlockShape;
    VkBool32    residencyAlignedMipSize;
    VkBool32    residencyNonResidentStrict;
} VkPhysicalDeviceSparseProperties;

typedef struct VkPhysicalDeviceProperties {
    uint32_t                            apiVersion;
    uint32_t                            driverVersion;
    uint32_t                            vendorID;
    uint32_t                            deviceID;
    VkPhysicalDeviceType                deviceType;
    char                                deviceName[VK_MAX_PHYSICAL_DEVICE_NAME_SIZE];
    uint8_t                             pipelineCacheUUID[VK_UUID_SIZE];
    VkPhysicalDeviceLimits              limits;
    VkPhysicalDeviceSparseProperties    sparseProperties;
} VkPhysicalDeviceProperties;

typedef struct VkPhysicalDeviceProperties2 {
    VkStructureType               sType;
    void*                         pNext;
    VkPhysicalDeviceProperties    properties;
} VkPhysicalDeviceProperties2;

typedef struct VkPhysicalDeviceFloatControlsProperties {
    VkStructureType                      sType;
    void*                                pNext;
    VkShaderFloatControlsIndependence    denormBehaviorIndependence;
    VkShaderFloatControlsIndependence    roundingModeIndependence;
    VkBool32                             shaderSignedZeroInfNanPreserveFloat16;
    VkBool32                             shaderSignedZeroInfNanPreserveFloat32;
    VkBool32                             shaderSignedZeroInfNanPreserveFloat64;
    VkBool32                             shaderDenormPreserveFloat16;
    VkBool32                             shaderDenormPreserveFloat32;
    VkBool32                             shaderDenormPreserveFloat64;
    VkBool32                             shaderDenormFlushToZeroFloat16;
    VkBool32                             shaderDenormFlushToZeroFloat32;
    VkBool32                             shaderDenormFlushToZeroFloat64;
    VkBool32                             shaderRoundingModeRTEFloat16;
    VkBool32                             shaderRoundingModeRTEFloat32;
    VkBool32                             shaderRoundingModeRTEFloat64;
    VkBool32                             shaderRoundingModeRTZFloat16;
    VkBool32                             shaderRoundingModeRTZFloat32;
    VkBool32                             shaderRoundingModeRTZFloat64;
} VkPhysicalDeviceFloatControlsProperties;

typedef struct VkExtent3D {
    uint32_t    width;
    uint32_t    height;
    uint32_t    depth;
} VkExtent3D;

typedef struct VkQueueFamilyProperties {
    VkQueueFlags    queueFlags;
    uint32_t        queueCount;
    uint32_t        timestampValidBits;
    VkExtent3D      minImageTransferGranularity;
} VkQueueFamilyProperties;

typedef struct VkPhysicalDeviceFeatures {
    VkBool32    robustBufferAccess;
    VkBool32    fullDrawIndexUint32;
    VkBool32    imageCubeArray;
    VkBool32    independentBlend;
    VkBool32    geometryShader;
    VkBool32    tessellationShader;
    VkBool32    sampleRateShading;
    VkBool32    dualSrcBlend;
    VkBool32    logicOp;
    VkBool32    multiDrawIndirect;
    VkBool32    drawIndirectFirstInstance;
    VkBool32    depthClamp;
    VkBool32    depthBiasClamp;
    VkBool32    fillModeNonSolid;
    VkBool32    depthBounds;
    VkBool32    wideLines;
    VkBool32    largePoints;
    VkBool32    alphaToOne;
    VkBool32    multiViewport;
    VkBool32    samplerAnisotropy;
    VkBool32    textureCompressionETC2;
    VkBool32    textureCompressionASTC_LDR;
    VkBool32    textureCompressionBC;
    VkBool32    occlusionQueryPrecise;
    VkBool32    pipelineStatisticsQuery;
    VkBool32    vertexPipelineStoresAndAtomics;
    VkBool32    fragmentStoresAndAtomics;
    VkBool32    shaderTessellationAndGeometryPointSize;
    VkBool32    shaderImageGatherExtended;
    VkBool32    shaderStorageImageExtendedFormats;
    VkBool32    shaderStorageImageMultisample;
    VkBool32    shaderStorageImageReadWithoutFormat;
    VkBool32    shaderStorageImageWriteWithoutFormat;
    VkBool32    shaderUniformBufferArrayDynamicIndexing;
    VkBool32    shaderSampledImageArrayDynamicIndexing;
    VkBool32    shaderStorageBufferArrayDynamicIndexing;
    VkBool32    shaderStorageImageArrayDynamicIndexing;
    VkBool32    shaderClipDistance;
    VkBool32    shaderCullDistance;
    VkBool32    shaderFloat64;
    VkBool32    shaderInt64;
    VkBool32    shaderInt16;
    VkBool32    shaderResourceResidency;
    VkBool32    shaderResourceMinLod;
    VkBool32    sparseBinding;
    VkBool32    sparseResidencyBuffer;
    VkBool32    sparseResidencyImage2D;
    VkBool32    sparseResidencyImage3D;
    VkBool32    sparseResidency2Samples;
    VkBool32    sparseResidency4Samples;
    VkBool32    sparseResidency8Samples;
    VkBool32    sparseResidency16Samples;
    VkBool32    sparseResidencyAliased;
    VkBool32    variableMultisampleRate;
    VkBool32    inheritedQueries;
} VkPhysicalDeviceFeatures;

typedef struct VkPhysicalDeviceFeatures2 {
    VkStructureType             sType;
    void*                       pNext;
    VkPhysicalDeviceFeatures    features;
} VkPhysicalDeviceFeatures2;

typedef struct VkPhysicalDeviceVulkan13Features {
    VkStructureType    sType;
    void*              pNext;
    VkBool32           robustImageAccess;
    VkBool32           inlineUniformBlock;
    VkBool32           descriptorBindingInlineUniformBlockUpdateAfterBind;
    VkBool32           pipelineCreationCacheControl;
    VkBool32           privateData;
    VkBool32           shaderDemoteToHelperInvocation;
    VkBool32           shaderTerminateInvocation;
    VkBool32           subgroupSizeControl;
    VkBool32           computeFullSubgroups;
    VkBool32           synchronization2;
    VkBool32           textureCompressionASTC_HDR;
    VkBool32           shaderZeroInitializeWorkgroupMemory;
    VkBool32           dynamicRendering;
    VkBool32           shaderIntegerDotProduct;
    VkBool32           maintenance4;
} VkPhysicalDeviceVulkan13Features;

typedef struct VkDeviceQueueCreateInfo {
    VkStructureType             sType;
    const void*                 pNext;
    VkDeviceQueueCreateFlags    flags;
    uint32_t                    queueFamilyIndex;
    uint32_t                    queueCount;
    const float*                pQueuePriorities;
} VkDeviceQueueCreateInfo;

typedef struct VkDeviceCreateInfo {
    VkStructureType                    sType;
    const void*                        pNext;
    VkDeviceCreateFlags                flags;
    uint32_t                           queueCreateInfoCount;
    const VkDeviceQueueCreateInfo*     pQueueCreateInfos;
    // enabledLayerCount is legacy and not used
    uint32_t                           enabledLayerCount;
    // ppEnabledLayerNames is legacy and not used
    const char* const*                 ppEnabledLayerNames;
    uint32_t                           enabledExtensionCount;
    const char* const*                 ppEnabledExtensionNames;
    const VkPhysicalDeviceFeatures*    pEnabledFeatures;
} VkDeviceCreateInfo;

typedef struct VkMemoryType {
    VkMemoryPropertyFlags    propertyFlags;
    uint32_t                 heapIndex;
} VkMemoryType;

typedef struct VkMemoryHeap {
    VkDeviceSize         size;
    VkMemoryHeapFlags    flags;
} VkMemoryHeap;

typedef struct VkPhysicalDeviceMemoryProperties {
    uint32_t        memoryTypeCount;
    VkMemoryType    memoryTypes[VK_MAX_MEMORY_TYPES];
    uint32_t        memoryHeapCount;
    VkMemoryHeap    memoryHeaps[VK_MAX_MEMORY_HEAPS];
} VkPhysicalDeviceMemoryProperties;

typedef struct VkBufferCreateInfo {
    VkStructureType        sType;
    const void*            pNext;
    VkBufferCreateFlags    flags;
    VkDeviceSize           size;
    VkBufferUsageFlags     usage;
    VkSharingMode          sharingMode;
    uint32_t               queueFamilyIndexCount;
    const uint32_t*        pQueueFamilyIndices;
} VkBufferCreateInfo;

typedef struct VkMemoryRequirements {
    VkDeviceSize    size;
    VkDeviceSize    alignment;
    uint32_t        memoryTypeBits;
} VkMemoryRequirements;

typedef struct VkMemoryAllocateInfo {
    VkStructureType    sType;
    const void*        pNext;
    VkDeviceSize       allocationSize;
    uint32_t           memoryTypeIndex;
} VkMemoryAllocateInfo;

typedef struct VkShaderModuleCreateInfo {
    VkStructureType              sType;
    const void*                  pNext;
    VkShaderModuleCreateFlags    flags;
    size_t                       codeSize;
    const uint32_t*              pCode;
} VkShaderModuleCreateInfo;

typedef struct VkDescriptorSetLayoutBinding {
    uint32_t              binding;
    VkDescriptorType      descriptorType;
    uint32_t              descriptorCount;
    VkShaderStageFlags    stageFlags;
    const VkSampler*      pImmutableSamplers;
} VkDescriptorSetLayoutBinding;

typedef struct VkDescriptorSetLayoutCreateInfo {
    VkStructureType                        sType;
    const void*                            pNext;
    VkDescriptorSetLayoutCreateFlags       flags;
    uint32_t                               bindingCount;
    const VkDescriptorSetLayoutBinding*    pBindings;
} VkDescriptorSetLayoutCreateInfo;

typedef struct VkPushConstantRange {
    VkShaderStageFlags    stageFlags;
    uint32_t              offset;
    uint32_t              size;
} VkPushConstantRange;

typedef struct VkPipelineLayoutCreateInfo {
    VkStructureType                 sType;
    const void*                     pNext;
    VkPipelineLayoutCreateFlags     flags;
    uint32_t                        setLayoutCount;
    const VkDescriptorSetLayout*    pSetLayouts;
    uint32_t                        pushConstantRangeCount;
    const VkPushConstantRange*      pPushConstantRanges;
} VkPipelineLayoutCreateInfo;

typedef struct VkSpecializationMapEntry {
    uint32_t    constantID;
    uint32_t    offset;
    size_t      size;
} VkSpecializationMapEntry;

typedef struct VkSpecializationInfo {
    uint32_t                           mapEntryCount;
    const VkSpecializationMapEntry*    pMapEntries;
    size_t                             dataSize;
    const void*                        pData;
} VkSpecializationInfo;

typedef struct VkPipelineShaderStageCreateInfo {
    VkStructureType                     sType;
    const void*                         pNext;
    VkPipelineShaderStageCreateFlags    flags;
    VkShaderStageFlagBits               stage;
    VkShaderModule                      module;
    const char*                         pName;
    const VkSpecializationInfo*         pSpecializationInfo;
} VkPipelineShaderStageCreateInfo;

typedef struct VkComputePipelineCreateInfo {
    VkStructureType                    sType;
    const void*                        pNext;
    VkPipelineCreateFlags              flags;
    VkPipelineShaderStageCreateInfo    stage;
    VkPipelineLayout                   layout;
    VkPipeline                         basePipelineHandle;
    int32_t                            basePipelineIndex;
} VkComputePipelineCreateInfo;

typedef struct VkDescriptorPoolSize {
    VkDescriptorType    type;
    uint32_t            descriptorCount;
} VkDescriptorPoolSize;

typedef struct VkDescriptorPoolCreateInfo {
    VkStructureType                sType;
    const void*                    pNext;
    VkDescriptorPoolCreateFlags    flags;
    uint32_t                       maxSets;
    uint32_t                       poolSizeCount;
    const VkDescriptorPoolSize*    pPoolSizes;
} VkDescriptorPoolCreateInfo;

typedef struct VkDescriptorSetAllocateInfo {
    VkStructureType                 sType;
    const void*                     pNext;
    VkDescriptorPool                descriptorPool;
    uint32_t                        descriptorSetCount;
    const VkDescriptorSetLayout*    pSetLayouts;
} VkDescriptorSetAllocateInfo;

typedef struct VkDescriptorBufferInfo {
    VkBuffer        buffer;
    VkDeviceSize    offset;
    VkDeviceSize    range;
} VkDescriptorBufferInfo;

typedef struct VkWriteDescriptorSet {
    VkStructureType                  sType;
    const void*                      pNext;
    VkDescriptorSet                  dstSet;
    uint32_t                         dstBinding;
    uint32_t                         dstArrayElement;
    uint32_t                         descriptorCount;
    VkDescriptorType                 descriptorType;
    const VkDescriptorImageInfo*     pImageInfo;
    const VkDescriptorBufferInfo*    pBufferInfo;
    const VkBufferView*              pTexelBufferView;
} VkWriteDescriptorSet;

typedef struct VkCommandPoolCreateInfo {
    VkStructureType             sType;
    const void*                 pNext;
    VkCommandPoolCreateFlags    flags;
    uint32_t                    queueFamilyIndex;
} VkCommandPoolCreateInfo;

typedef struct VkCommandBufferAllocateInfo {
    VkStructureType         sType;
    const void*             pNext;
    VkCommandPool           commandPool;
    VkCommandBufferLevel    level;
    uint32_t                commandBufferCount;
} VkCommandBufferAllocateInfo;

typedef struct VkCommandBufferBeginInfo {
    VkStructureType                          sType;
    const void*                              pNext;
    VkCommandBufferUsageFlags                flags;
    const VkCommandBufferInheritanceInfo*    pInheritanceInfo;
} VkCommandBufferBeginInfo;

typedef struct VkMemoryBarrier {
    VkStructureType    sType;
    const void*        pNext;
    VkAccessFlags      srcAccessMask;
    VkAccessFlags      dstAccessMask;
} VkMemoryBarrier;

typedef struct VkSubmitInfo {
    VkStructureType                sType;
    const void*                    pNext;
    uint32_t                       waitSemaphoreCount;
    const VkSemaphore*             pWaitSemaphores;
    const VkPipelineStageFlags*    pWaitDstStageMask;
    uint32_t                       commandBufferCount;
    const VkCommandBuffer*         pCommandBuffers;
    uint32_t                       signalSemaphoreCount;
    const VkSemaphore*             pSignalSemaphores;
} VkSubmitInfo;

typedef struct VkFenceCreateInfo {
    VkStructureType       sType;
    const void*           pNext;
    VkFenceCreateFlags    flags;
} VkFenceCreateInfo;

#define VK_STRUCTURE_TYPE_APPLICATION_INFO 0
#define VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO 1
#define VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_PROPERTIES_2 1000059001
#define VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_FLOAT_CONTROLS_PROPERTIES 1000197000
#define VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_FEATURES_2 1000059000
#define VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_VULKAN_1_3_FEATURES 53
#define VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO 2
#define VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO 3
#define VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO 12
#define VK_STRUCTURE_TYPE_MEMORY_ALLOCATE_INFO 5
#define VK_STRUCTURE_TYPE_SHADER_MODULE_CREATE_INFO 16
#define VK_STRUCTURE_TYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO 32
#define VK_STRUCTURE_TYPE_PIPELINE_LAYOUT_CREATE_INFO 30
#define VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO 18
#define VK_STRUCTURE_TYPE_COMPUTE_PIPELINE_CREATE_INFO 29
#define VK_STRUCTURE_TYPE_DESCRIPTOR_POOL_CREATE_INFO 33
#define VK_STRUCTURE_TYPE_DESCRIPTOR_SET_ALLOCATE_INFO 34
#define VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET 35
#define VK_STRUCTURE_TYPE_COMMAND_POOL_CREATE_INFO 39
#define VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO 40
#define VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO 42
#define VK_STRUCTURE_TYPE_MEMORY_BARRIER 46
#define VK_STRUCTURE_TYPE_SUBMIT_INFO 4
#define VK_STRUCTURE_TYPE_FENCE_CREATE_INFO 8
#define VK_PHYSICAL_DEVICE_TYPE_DISCRETE_GPU 2
#define VK_PHYSICAL_DEVICE_TYPE_INTEGRATED_GPU 1
#define VK_PHYSICAL_DEVICE_TYPE_CPU 4
#define VK_QUEUE_COMPUTE_BIT 0x00000002
#define VK_MEMORY_PROPERTY_DEVICE_LOCAL_BIT 0x00000001
#define VK_MEMORY_PROPERTY_HOST_VISIBLE_BIT 0x00000002
#define VK_MEMORY_PROPERTY_HOST_COHERENT_BIT 0x00000004
#define VK_MEMORY_PROPERTY_HOST_CACHED_BIT 0x00000008
#define VK_BUFFER_USAGE_TRANSFER_SRC_BIT 0x00000001
#define VK_BUFFER_USAGE_TRANSFER_DST_BIT 0x00000002
#define VK_PIPELINE_STAGE_TRANSFER_BIT 0x00001000
#define VK_ACCESS_TRANSFER_READ_BIT 0x00000800
#define VK_ACCESS_TRANSFER_WRITE_BIT 0x00001000
#define VK_BUFFER_USAGE_STORAGE_BUFFER_BIT 0x00000020
#define VK_BUFFER_USAGE_UNIFORM_BUFFER_BIT 0x00000010
#define VK_SHADER_STAGE_COMPUTE_BIT 0x00000020
#define VK_DESCRIPTOR_TYPE_STORAGE_BUFFER 7
#define VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER 6
#define VK_COMMAND_POOL_CREATE_RESET_COMMAND_BUFFER_BIT 0x00000002
#define VK_COMMAND_BUFFER_LEVEL_PRIMARY 0
#define VK_COMMAND_BUFFER_USAGE_ONE_TIME_SUBMIT_BIT 0x00000001
#define VK_PIPELINE_BIND_POINT_COMPUTE 1
#define VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT 0x00000800
#define VK_PIPELINE_STAGE_HOST_BIT 0x00004000
#define VK_ACCESS_SHADER_WRITE_BIT 0x00000040
#define VK_ACCESS_HOST_READ_BIT 0x00002000
#define VK_ACCESS_HOST_WRITE_BIT 0x00004000
#define VK_ACCESS_SHADER_READ_BIT 0x00000020
#define VK_ACCESS_UNIFORM_READ_BIT 0x00000008
#define VK_SUCCESS 0
#define VK_TIMEOUT 2
#define VK_ERROR_DEVICE_LOST -4
#define VK_ERROR_OUT_OF_DEVICE_MEMORY -2
#define VK_ERROR_OUT_OF_HOST_MEMORY -1
#define VK_ERROR_INITIALIZATION_FAILED -3
#define VK_ERROR_INCOMPATIBLE_DRIVER -9
#define VK_ERROR_FEATURE_NOT_PRESENT -8
#define VK_SHARING_MODE_EXCLUSIVE 0

typedef struct VkBufferCopy {
    VkDeviceSize    srcOffset;
    VkDeviceSize    dstOffset;
    VkDeviceSize    size;
} VkBufferCopy;

// ---- The drivers for the GPU nodes ----
//
// At vkCreateInstance the Vulkan loader loads every installed driver (ICD),
// and a driver maps its libraries even when it finds no device: NVIDIA's
// maps 39 MB, llvmpipe pulls in LLVM. With VK_LUNARG_direct_driver_loading
// the program loads only the drivers of the kernel drivers behind its GPU
// nodes. Whatever this code cannot tell goes to the loader's full search: a
// node of another kernel driver, no /sys, a driver library that is not
// installed, a loader or driver without the extension, fewer devices than
// GPU nodes, a VK_* variable that picks the drivers, or
// MARMOT_GPU_VULKAN_DEVICE (its numbers are vulkaninfo's, from the full
// search).

#define VK_STRUCTURE_TYPE_DIRECT_DRIVER_LOADING_INFO_LUNARG 1000459000
#define VK_STRUCTURE_TYPE_DIRECT_DRIVER_LOADING_LIST_LUNARG 1000459001
#define VK_DIRECT_DRIVER_LOADING_MODE_EXCLUSIVE_LUNARG 0

typedef PFN_vkVoidFunction vkGetInstanceProcAddr_t(VkInstance, const char *);
typedef struct VkDirectDriverLoadingInfoLUNARG {
  VkStructureType sType;
  const void *pNext;
  VkFlags flags;
  vkGetInstanceProcAddr_t *pfnGetInstanceProcAddr;
} VkDirectDriverLoadingInfoLUNARG;
typedef struct VkDirectDriverLoadingListLUNARG {
  VkStructureType sType;
  const void *pNext;
  int32_t mode;
  uint32_t driverCount;
  const VkDirectDriverLoadingInfoLUNARG *pDrivers;
} VkDirectDriverLoadingListLUNARG;

// vk_libs maps a kernel driver to its Vulkan driver library.
static const struct {
  const char *kmod, *lib;
} vk_libs[] = {
    {"nvidia", "libGLX_nvidia.so.0"},     {"i915", "libvulkan_intel.so"},
    {"xe", "libvulkan_intel.so"},         {"amdgpu", "libvulkan_radeon.so"},
    {"nouveau", "libvulkan_nouveau.so"},
};
#define VK_NLIBS (sizeof vk_libs / sizeof vk_libs[0])

// vk_direct fills d (VK_NLIBS entries) with the drivers for the GPU nodes
// and returns how many GPUs the nodes show, or 0 for the full search.
static uint32_t vk_direct(VkDirectDriverLoadingInfoLUNARG *d, uint32_t *nd) {
  static const char *const pick[] = {"VK_ICD_FILENAMES", "VK_DRIVER_FILES",
                                     "VK_ADD_DRIVER_FILES", "VK_LOADER_DRIVERS_SELECT",
                                     "VK_LOADER_DRIVERS_DISABLE", "MARMOT_GPU_VULKAN_DEVICE"};
  for (size_t i = 0; i < sizeof pick / sizeof pick[0]; i++) {
    const char *v = rt_getenv(pick[i]);
    if (v && v[0])
      return 0;
  }
  bool want[VK_NLIBS] = {0};
  uint32_t gpus = 0;
  char p[64], l[256];
  for (int i = 128; i < 192; i++) {
    snprintf(p, sizeof p, "/dev/dri/renderD%d", i);
    if (access(p, F_OK) != 0)
      continue;
    snprintf(p, sizeof p, "/sys/class/drm/renderD%d/device/uevent", i);
    FILE *f = fopen(p, "r");
    const char *k = NULL;
    while (f && !k && fgets(l, sizeof l, f))
      if (!strncmp(l, "DRIVER=", 7))
        k = l + 7, l[strcspn(l, "\n")] = 0;
    if (f)
      fclose(f);
    if (!k)
      return 0;
    if (!strcmp(k, "vgem") || !strcmp(k, "vkms")) // no GPU behind these
      continue;
    size_t j = 0;
    while (j < VK_NLIBS && strcmp(k, vk_libs[j].kmod))
      j++;
    if (j == VK_NLIBS)
      return 0;
    want[j] = true;
    gpus++;
  }
  // Without nvidia-drm, NVIDIA GPUs have /dev/nvidiaN nodes only.
  if (!want[0] && access("/dev/nvidiactl", F_OK) == 0)
    for (int i = 0; i < 64; i++) {
      snprintf(p, sizeof p, "/dev/nvidia%d", i);
      if (access(p, F_OK) == 0)
        want[0] = true, gpus++;
    }
  *nd = 0;
  for (size_t j = 0; j < VK_NLIBS; j++) {
    bool dup = false;
    for (size_t k = 0; k < j; k++)
      dup |= want[k] && !strcmp(vk_libs[k].lib, vk_libs[j].lib);
    if (!want[j] || dup)
      continue;
    void *h = dlopen(vk_libs[j].lib, RTLD_NOW | RTLD_LOCAL);
    vkGetInstanceProcAddr_t *g = h ? (vkGetInstanceProcAddr_t *)dlsym(h, "vk_icdGetInstanceProcAddr") : NULL;
    if (!g)
      return 0;
    d[(*nd)++] = (VkDirectDriverLoadingInfoLUNARG){
        .sType = VK_STRUCTURE_TYPE_DIRECT_DRIVER_LOADING_INFO_LUNARG,
        .pfnGetInstanceProcAddr = g};
  }
  return gpus;
}

// ---- The device ----

#define F(name) static __typeof__(name##_t) *name
typedef void vkDestroyInstance_t(VkInstance, const VkAllocationCallbacks *);
typedef VkResult vkCreateInstance_t(const VkInstanceCreateInfo *, const VkAllocationCallbacks *, VkInstance *);
typedef PFN_vkVoidFunction vkGetDeviceProcAddr_t(VkDevice, const char *);
typedef VkResult vkEnumeratePhysicalDevices_t(VkInstance, uint32_t *, VkPhysicalDevice *);
typedef void vkGetPhysicalDeviceProperties2_t(VkPhysicalDevice, VkPhysicalDeviceProperties2 *);
typedef void vkGetPhysicalDeviceFeatures2_t(VkPhysicalDevice, VkPhysicalDeviceFeatures2 *);
typedef void vkGetPhysicalDeviceQueueFamilyProperties_t(VkPhysicalDevice, uint32_t *, VkQueueFamilyProperties *);
typedef void vkGetPhysicalDeviceMemoryProperties_t(VkPhysicalDevice, VkPhysicalDeviceMemoryProperties *);
typedef VkResult vkCreateDevice_t(VkPhysicalDevice, const VkDeviceCreateInfo *, const VkAllocationCallbacks *, VkDevice *);
typedef void vkGetDeviceQueue_t(VkDevice, uint32_t, uint32_t, VkQueue *);
typedef VkResult vkCreateBuffer_t(VkDevice, const VkBufferCreateInfo *, const VkAllocationCallbacks *, VkBuffer *);
typedef void vkDestroyBuffer_t(VkDevice, VkBuffer, const VkAllocationCallbacks *);
typedef void vkGetBufferMemoryRequirements_t(VkDevice, VkBuffer, VkMemoryRequirements *);
typedef VkResult vkAllocateMemory_t(VkDevice, const VkMemoryAllocateInfo *, const VkAllocationCallbacks *, VkDeviceMemory *);
typedef void vkFreeMemory_t(VkDevice, VkDeviceMemory, const VkAllocationCallbacks *);
typedef VkResult vkBindBufferMemory_t(VkDevice, VkBuffer, VkDeviceMemory, VkDeviceSize);
typedef VkResult vkMapMemory_t(VkDevice, VkDeviceMemory, VkDeviceSize, VkDeviceSize, VkFlags, void **);
typedef VkResult vkCreateShaderModule_t(VkDevice, const VkShaderModuleCreateInfo *, const VkAllocationCallbacks *, VkShaderModule *);
typedef void vkDestroyShaderModule_t(VkDevice, VkShaderModule, const VkAllocationCallbacks *);
typedef VkResult vkCreateDescriptorSetLayout_t(VkDevice, const VkDescriptorSetLayoutCreateInfo *, const VkAllocationCallbacks *, VkDescriptorSetLayout *);
typedef void vkDestroyDescriptorSetLayout_t(VkDevice, VkDescriptorSetLayout, const VkAllocationCallbacks *);
typedef VkResult vkCreatePipelineLayout_t(VkDevice, const VkPipelineLayoutCreateInfo *, const VkAllocationCallbacks *, VkPipelineLayout *);
typedef void vkDestroyPipelineLayout_t(VkDevice, VkPipelineLayout, const VkAllocationCallbacks *);
typedef VkResult vkCreateComputePipelines_t(VkDevice, VkPipelineCache, uint32_t, const VkComputePipelineCreateInfo *, const VkAllocationCallbacks *, VkPipeline *);
typedef void vkDestroyPipeline_t(VkDevice, VkPipeline, const VkAllocationCallbacks *);
typedef VkResult vkCreateDescriptorPool_t(VkDevice, const VkDescriptorPoolCreateInfo *, const VkAllocationCallbacks *, VkDescriptorPool *);
typedef void vkDestroyDescriptorPool_t(VkDevice, VkDescriptorPool, const VkAllocationCallbacks *);
typedef VkResult vkAllocateDescriptorSets_t(VkDevice, const VkDescriptorSetAllocateInfo *, VkDescriptorSet *);
typedef void vkUpdateDescriptorSets_t(VkDevice, uint32_t, const VkWriteDescriptorSet *, uint32_t, const void *);
typedef VkResult vkCreateCommandPool_t(VkDevice, const VkCommandPoolCreateInfo *, const VkAllocationCallbacks *, VkCommandPool *);
typedef VkResult vkAllocateCommandBuffers_t(VkDevice, const VkCommandBufferAllocateInfo *, VkCommandBuffer *);
typedef VkResult vkResetCommandBuffer_t(VkCommandBuffer, VkFlags);
typedef VkResult vkBeginCommandBuffer_t(VkCommandBuffer, const VkCommandBufferBeginInfo *);
typedef VkResult vkEndCommandBuffer_t(VkCommandBuffer);
typedef void vkCmdBindPipeline_t(VkCommandBuffer, int32_t, VkPipeline);
typedef void vkCmdBindDescriptorSets_t(VkCommandBuffer, int32_t, VkPipelineLayout, uint32_t, uint32_t, const VkDescriptorSet *, uint32_t, const uint32_t *);
typedef void vkCmdDispatch_t(VkCommandBuffer, uint32_t, uint32_t, uint32_t);
typedef void vkCmdPipelineBarrier_t(VkCommandBuffer, VkPipelineStageFlags, VkPipelineStageFlags, VkFlags, uint32_t, const VkMemoryBarrier *, uint32_t, const void *, uint32_t, const void *);
typedef void vkCmdCopyBuffer_t(VkCommandBuffer, VkBuffer, VkBuffer, uint32_t, const VkBufferCopy *);
typedef VkResult vkCreateFence_t(VkDevice, const VkFenceCreateInfo *, const VkAllocationCallbacks *, VkFence *);
typedef VkResult vkResetFences_t(VkDevice, uint32_t, const VkFence *);
typedef VkResult vkWaitForFences_t(VkDevice, uint32_t, const VkFence *, VkBool32, uint64_t);
typedef VkResult vkQueueSubmit_t(VkQueue, uint32_t, const VkSubmitInfo *, VkFence);

F(vkCreateInstance); F(vkDestroyInstance); F(vkGetInstanceProcAddr); F(vkGetDeviceProcAddr);
F(vkEnumeratePhysicalDevices); F(vkGetPhysicalDeviceProperties2);
F(vkGetPhysicalDeviceFeatures2); F(vkGetPhysicalDeviceQueueFamilyProperties);
F(vkGetPhysicalDeviceMemoryProperties); F(vkCreateDevice); F(vkGetDeviceQueue);
F(vkCreateBuffer); F(vkDestroyBuffer); F(vkGetBufferMemoryRequirements);
F(vkAllocateMemory); F(vkFreeMemory); F(vkBindBufferMemory); F(vkMapMemory);
F(vkCreateShaderModule); F(vkDestroyShaderModule);
F(vkCreateDescriptorSetLayout); F(vkDestroyDescriptorSetLayout);
F(vkCreatePipelineLayout); F(vkDestroyPipelineLayout);
F(vkCreateComputePipelines); F(vkDestroyPipeline);
F(vkCreateDescriptorPool); F(vkDestroyDescriptorPool);
F(vkAllocateDescriptorSets); F(vkUpdateDescriptorSets);
F(vkCreateCommandPool); F(vkAllocateCommandBuffers); F(vkResetCommandBuffer);
F(vkBeginCommandBuffer); F(vkEndCommandBuffer); F(vkCmdBindPipeline);
F(vkCmdBindDescriptorSets); F(vkCmdDispatch); F(vkCmdPipelineBarrier); F(vkCmdCopyBuffer);
F(vkCreateFence); F(vkResetFences); F(vkWaitForFences); F(vkQueueSubmit);
#undef F

static int vk_state; // 0 not tried, 1 ready, 2 unavailable, 3 in progress
static VkInstance inst;
static VkPhysicalDevice phys;
static VkDevice dev;
static VkQueue queue;
static VkCommandPool cpool;
static VkCommandBuffer cmd;
static VkFence fence;
static VkPhysicalDeviceProperties props;
static VkPhysicalDeviceMemoryProperties memprops;
static uint32_t vk_flags; // RT_VK_DENORM: float controls keep 32-bit subnormals
static char vk_why[200];  // why there is no device, when one was asked for

#define RT_VK_DENORM 1u
#define RT_VK_INT64 2u // shaderInt64: the exact Sin and Cos (package kmath)

// usable reports whether p runs the kernels: Vulkan 1.3, a compute queue,
// the float controls and zero-initialized workgroup memory. *family is the
// compute queue family.
static bool usable(VkPhysicalDevice p, uint32_t *family) {
  VkPhysicalDeviceFloatControlsProperties fc = {
      .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_FLOAT_CONTROLS_PROPERTIES};
  VkPhysicalDeviceProperties2 p2 = {
      .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_PROPERTIES_2, .pNext = &fc};
  vkGetPhysicalDeviceProperties2(p, &p2);
  if (p2.properties.apiVersion < ((1u << 22) | (3u << 12)))
    return false;
  if (p2.properties.deviceType == VK_PHYSICAL_DEVICE_TYPE_CPU)
    return false; // a CPU driver (llvmpipe): the CPU device is faster
  if (!fc.shaderSignedZeroInfNanPreserveFloat32 ||
      !fc.shaderRoundingModeRTEFloat32)
    return false;
  VkPhysicalDeviceVulkan13Features f13 = {
      .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_VULKAN_1_3_FEATURES};
  VkPhysicalDeviceFeatures2 f2 = {
      .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_FEATURES_2, .pNext = &f13};
  vkGetPhysicalDeviceFeatures2(p, &f2);
  if (!f13.shaderZeroInitializeWorkgroupMemory)
    return false;
  uint32_t nq = 0;
  vkGetPhysicalDeviceQueueFamilyProperties(p, &nq, NULL);
  VkQueueFamilyProperties qs[16];
  if (nq > 16)
    nq = 16;
  vkGetPhysicalDeviceQueueFamilyProperties(p, &nq, qs);
  for (uint32_t i = 0; i < nq; i++)
    if (qs[i].queueFlags & VK_QUEUE_COMPUTE_BIT) {
      *family = i;
      return true;
    }
  return false;
}

// gpu_nodes reports whether the machine has a GPU device node: a DRM render
// node or the NVIDIA control device. Without one no driver can offer a GPU,
// and loading the Vulkan drivers to find that out costs 35 to 45 MB and
// 20 to 30 ms (each driver maps its libraries).
static bool gpu_nodes(void) {
  if (access("/dev/nvidiactl", F_OK) == 0)
    return true;
  char p[] = "/dev/dri/renderD128";
  for (int i = 128; i < 192; i++) {
    p[16] = (char)('0' + i / 100);
    p[17] = (char)('0' + i / 10 % 10);
    p[18] = (char)('0' + i % 10);
    if (access(p, F_OK) == 0)
      return true;
  }
  return false;
}

static bool vk_init(void) {
  const char *e = rt_getenv("MARMOT_GPU");
  if (e && e[0] == '0')
    return false;
  if (!gpu_nodes()) {
    snprintf(vk_why, sizeof vk_why, "this machine has no GPU device node (/dev/dri/renderD*, /dev/nvidiactl)");
    return false;
  }
  void *lib = dlopen("libvulkan.so.1", RTLD_NOW | RTLD_LOCAL);
  if (!lib)
    snprintf(vk_why, sizeof vk_why, "libvulkan.so.1 is not installed");
  if (!lib)
    return false;
  *(void **)&vkGetInstanceProcAddr = dlsym(lib, "vkGetInstanceProcAddr");
  if (!vkGetInstanceProcAddr)
    return false;
#define I(name) *(void **)&name = (void *)vkGetInstanceProcAddr(inst, #name)
  I(vkCreateInstance);
  if (!vkCreateInstance)
    return false;
  VkDirectDriverLoadingInfoLUNARG drv[VK_NLIBS];
  uint32_t ndrv = 0, gpus = vk_direct(drv, &ndrv);
  static const char *const direct[] = {"VK_LUNARG_direct_driver_loading"};
  VkDirectDriverLoadingListLUNARG dl = {.sType = VK_STRUCTURE_TYPE_DIRECT_DRIVER_LOADING_LIST_LUNARG,
                                        .mode = VK_DIRECT_DRIVER_LOADING_MODE_EXCLUSIVE_LUNARG,
                                        .driverCount = ndrv,
                                        .pDrivers = drv};
  VkPhysicalDevice ps[16];
  uint32_t np = 0;
  for (int full = gpus == 0; full < 2; full++) {
    VkApplicationInfo app = {.sType = VK_STRUCTURE_TYPE_APPLICATION_INFO,
                             .pEngineName = "marmot",
                             .apiVersion = (1u << 22) | (3u << 12)};
    VkInstanceCreateInfo ici = {.sType = VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO,
                                .pNext = full ? NULL : &dl,
                                .pApplicationInfo = &app,
                                .enabledExtensionCount = full ? 0 : 1,
                                .ppEnabledExtensionNames = full ? NULL : direct};
    inst = NULL;
    if (vkCreateInstance(&ici, NULL, &inst) != VK_SUCCESS) {
      if (full)
        return false;
      continue; // a loader without direct driver loading
    }
    I(vkDestroyInstance);
    I(vkGetDeviceProcAddr);
    I(vkEnumeratePhysicalDevices);
    I(vkGetPhysicalDeviceProperties2);
    I(vkGetPhysicalDeviceFeatures2);
    I(vkGetPhysicalDeviceQueueFamilyProperties);
    I(vkGetPhysicalDeviceMemoryProperties);
    I(vkCreateDevice);
    if (!vkDestroyInstance || !vkGetDeviceProcAddr || !vkEnumeratePhysicalDevices ||
        !vkGetPhysicalDeviceProperties2 || !vkGetPhysicalDeviceFeatures2 ||
        !vkGetPhysicalDeviceQueueFamilyProperties ||
        !vkGetPhysicalDeviceMemoryProperties || !vkCreateDevice)
      return false;
    np = 16;
    if (vkEnumeratePhysicalDevices(inst, &np, ps) < 0)
      np = 0;
    if (full || np >= gpus)
      break;
    vkDestroyInstance(inst, NULL); // a driver did not come up: ask the loader
  }
#undef I
  if (np == 0) {
    snprintf(vk_why, sizeof vk_why, "the Vulkan drivers offer no device");
    return false;
  }
  uint32_t family = 0, pick = np;
  const char *want = rt_getenv("MARMOT_GPU_VULKAN_DEVICE");
  if (want && want[0]) {
    uint32_t n = 0;
    for (const char *c = want; *c >= '0' && *c <= '9'; c++)
      n = n * 10 + (uint32_t)(*c - '0');
    if (n < np && usable(ps[n], &family))
      pick = n;
    if (pick == np) { // the device asked for is not there: no device
      if (n < np) {
        VkPhysicalDeviceProperties2 p2 = {
            .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_PROPERTIES_2};
        vkGetPhysicalDeviceProperties2(ps[n], &p2);
        snprintf(vk_why, sizeof vk_why, "Vulkan device %u (%s) lacks what the kernels need", n, p2.properties.deviceName);
      } else
        snprintf(vk_why, sizeof vk_why, "MARMOT_GPU_VULKAN_DEVICE=%u, but the Vulkan drivers offer %u device%s", n, np, np == 1 ? "" : "s");
      return false;
    }
  } else {
    for (int pass = 0; pass < 2 && pick == np; pass++)
      for (uint32_t i = 0; i < np && pick == np; i++) {
        VkPhysicalDeviceProperties2 p2 = {
            .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_PROPERTIES_2};
        vkGetPhysicalDeviceProperties2(ps[i], &p2);
        if ((pass == 1 ||
             p2.properties.deviceType == VK_PHYSICAL_DEVICE_TYPE_DISCRETE_GPU) &&
            usable(ps[i], &family))
          pick = i;
      }
    if (pick == np) {
      snprintf(vk_why, sizeof vk_why, "no Vulkan device has what the kernels need");
      return false;
    }
  }
  phys = ps[pick];
  VkPhysicalDeviceFloatControlsProperties fc = {
      .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_FLOAT_CONTROLS_PROPERTIES};
  VkPhysicalDeviceProperties2 p2 = {
      .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_PROPERTIES_2, .pNext = &fc};
  vkGetPhysicalDeviceProperties2(phys, &p2);
  props = p2.properties;
  if (fc.shaderDenormPreserveFloat32)
    vk_flags |= RT_VK_DENORM;
  vkGetPhysicalDeviceMemoryProperties(phys, &memprops);

  float prio = 1;
  VkDeviceQueueCreateInfo qci = {.sType = VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO,
                                 .queueFamilyIndex = family,
                                 .queueCount = 1,
                                 .pQueuePriorities = &prio};
  // 64-bit integers when the device has them: kernels built with
  // MARMOT_GPU_EXACT=1 use them, and run on the CPU device without them.
  VkPhysicalDeviceFeatures2 have = {.sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_FEATURES_2};
  vkGetPhysicalDeviceFeatures2(phys, &have);
  VkPhysicalDeviceFeatures feats = {.shaderInt64 = have.features.shaderInt64};
  if (have.features.shaderInt64)
    vk_flags |= RT_VK_INT64;
  VkPhysicalDeviceVulkan13Features f13 = {
      .sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_VULKAN_1_3_FEATURES,
      .shaderZeroInitializeWorkgroupMemory = 1};
  VkDeviceCreateInfo dci = {.sType = VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO,
                            .pNext = &f13,
                            .queueCreateInfoCount = 1,
                            .pQueueCreateInfos = &qci,
                            .pEnabledFeatures = &feats};
  if (vkCreateDevice(phys, &dci, NULL, &dev) != VK_SUCCESS)
    return false;
#define D(name)                                                                \
  if (!(*(void **)&name = (void *)vkGetDeviceProcAddr(dev, #name)))            \
    return false;
  D(vkGetDeviceQueue) D(vkCreateBuffer) D(vkDestroyBuffer)
  D(vkGetBufferMemoryRequirements) D(vkAllocateMemory) D(vkFreeMemory)
  D(vkBindBufferMemory) D(vkMapMemory) D(vkCreateShaderModule)
  D(vkDestroyShaderModule) D(vkCreateDescriptorSetLayout)
  D(vkDestroyDescriptorSetLayout) D(vkCreatePipelineLayout)
  D(vkDestroyPipelineLayout) D(vkCreateComputePipelines) D(vkDestroyPipeline)
  D(vkCreateDescriptorPool) D(vkDestroyDescriptorPool)
  D(vkAllocateDescriptorSets) D(vkUpdateDescriptorSets) D(vkCreateCommandPool)
  D(vkAllocateCommandBuffers) D(vkResetCommandBuffer) D(vkBeginCommandBuffer)
  D(vkEndCommandBuffer) D(vkCmdBindPipeline) D(vkCmdBindDescriptorSets)
  D(vkCmdDispatch) D(vkCmdPipelineBarrier) D(vkCmdCopyBuffer) D(vkCreateFence) D(vkResetFences)
  D(vkWaitForFences) D(vkQueueSubmit)
#undef D
  vkGetDeviceQueue(dev, family, 0, &queue);
  VkCommandPoolCreateInfo pci = {.sType = VK_STRUCTURE_TYPE_COMMAND_POOL_CREATE_INFO,
                                 .flags = VK_COMMAND_POOL_CREATE_RESET_COMMAND_BUFFER_BIT,
                                 .queueFamilyIndex = family};
  if (vkCreateCommandPool(dev, &pci, NULL, &cpool) != VK_SUCCESS)
    return false;
  VkCommandBufferAllocateInfo cai = {.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO,
                                     .commandPool = cpool,
                                     .level = VK_COMMAND_BUFFER_LEVEL_PRIMARY,
                                     .commandBufferCount = 1};
  if (vkAllocateCommandBuffers(dev, &cai, &cmd) != VK_SUCCESS)
    return false;
  VkFenceCreateInfo fci = {.sType = VK_STRUCTURE_TYPE_FENCE_CREATE_INFO};
  return vkCreateFence(dev, &fci, NULL, &fence) == VK_SUCCESS;
}

static bool vk_enter(void) {
  int s = __atomic_load_n(&vk_state, __ATOMIC_ACQUIRE);
  if (s == 0) {
    int z = 0;
    if (__atomic_compare_exchange_n(&vk_state, &z, 3, false, __ATOMIC_ACQ_REL,
                                    __ATOMIC_ACQUIRE)) {
      rt_entersyscall();
      bool ok = vk_init();
      rt_exitsyscall();
      __atomic_store_n(&vk_state, ok ? 1 : 2, __ATOMIC_RELEASE);
    }
  }
  if (__atomic_load_n(&vk_state, __ATOMIC_ACQUIRE) == 3) {
    rt_entersyscall();
    while (__atomic_load_n(&vk_state, __ATOMIC_ACQUIRE) == 3)
      os_usleep(200);
    rt_exitsyscall();
  }
  return __atomic_load_n(&vk_state, __ATOMIC_ACQUIRE) == 1;
}

// put appends s to buf (n bytes, NUL-terminated) at *l.
static void put(char *buf, int32_t n, size_t *l, const char *s) {
  for (; *s && *l + 1 < (size_t)n; s++)
    buf[(*l)++] = *s;
  buf[*l] = 0;
}

// say writes s into buf, with the VkResult r when it is not VK_SUCCESS.
static void say(char *buf, int32_t n, const char *s, VkResult r) {
  if (!buf || n <= 0)
    return;
  size_t l = 0;
  put(buf, n, &l, s);
  if (r == VK_SUCCESS)
    return;
  put(buf, n, &l, r == VK_ERROR_DEVICE_LOST             ? ": the device was lost"
                  : r == VK_ERROR_OUT_OF_DEVICE_MEMORY ? ": out of device memory"
                  : r == VK_ERROR_OUT_OF_HOST_MEMORY   ? ": out of host memory"
                                                       : ": Vulkan error");
  char num[16];
  int i = 15;
  int64_t v = r < 0 ? -(int64_t)r : r;
  num[i] = 0;
  do
    num[--i] = (char)('0' + v % 10);
  while ((v /= 10) && i > 1);
  if (r < 0)
    num[--i] = '-';
  put(buf, n, &l, " (VkResult ");
  put(buf, n, &l, num + i);
  put(buf, n, &l, ")");
}

RT_API int32_t rt_vk_available(void) { return vk_enter() ? 1 : 0; }

// rt_vk_why copies into out why there is no device, or "" when there is
// one or nothing to report (MARMOT_GPU=0, a failed driver call).
RT_API void rt_vk_why(char *out, int32_t len) {
  if (len > 0)
    snprintf(out, (size_t)len, "%s", vk_why);
}

// rt_vk_props fills out[0..6] with the device's flags (RT_VK_DENORM, RT_VK_INT64), the
// largest block (threads), its largest x, y and z, and the largest grid x
// (blocks), and name with the device name. It returns 1, or 0 without a
// device.
RT_API int32_t rt_vk_props(uint32_t *out, char *name, int32_t namelen) {
  if (!vk_enter())
    return 0;
  const VkPhysicalDeviceLimits *l = &props.limits;
  out[0] = vk_flags;
  out[1] = l->maxComputeWorkGroupInvocations;
  out[2] = l->maxComputeWorkGroupSize[0];
  out[3] = l->maxComputeWorkGroupSize[1];
  out[4] = l->maxComputeWorkGroupSize[2];
  out[5] = l->maxComputeWorkGroupCount[0];
  out[6] = l->maxComputeWorkGroupCount[1];
  if (name && namelen > 0)
    say(name, namelen, props.deviceName, VK_SUCCESS);
  return 1;
}

// A pipeline: the compute pipeline of one kernel and block size, with its
// layout and one descriptor set.
typedef struct vk_pipe {
  VkPipeline pipe;
  VkPipelineLayout layout;
  VkDescriptorSetLayout dsl;
  VkDescriptorPool pool;
  VkDescriptorSet set;
  int32_t nkinds;
  uint8_t kinds[32]; // per binding: 0 none, 1 storage buffer, 2 uniform
} vk_pipe;

// A buffer: host-visible memory mapped at map. On a device whose
// host-visible memory is not its own (a discrete GPU), the kernel uses dbuf
// in device memory, and a launch copies buf to dbuf before the kernel and
// back after it. Else dbuf is 0 and the kernel uses buf.
typedef struct vk_buf {
  VkBuffer buf;
  VkDeviceMemory mem;
  void *map;
  VkDeviceSize size;
  VkBuffer dbuf;
  VkDeviceMemory dmem;
} vk_buf;

RT_API void rt_vk_release_pipeline(void *p) {
  vk_pipe *v = p;
  if (!v)
    return;
  if (v->pipe)
    vkDestroyPipeline(dev, v->pipe, NULL);
  if (v->layout)
    vkDestroyPipelineLayout(dev, v->layout, NULL);
  if (v->pool)
    vkDestroyDescriptorPool(dev, v->pool, NULL);
  if (v->dsl)
    vkDestroyDescriptorSetLayout(dev, v->dsl, NULL);
  free(v);
}

// rt_vk_pipeline creates the compute pipeline of the SPIR-V module code
// (nbytes bytes, entry point main) for blocks of bx*by*bz threads. kinds[i]
// is the descriptor at binding i: 0 none, 1 storage buffer, 2 uniform
// buffer. It returns NULL with the reason in err.
RT_API void *rt_vk_pipeline(const uint32_t *code, uintptr_t nbytes,
                            const uint8_t *kinds, int32_t nkinds, uint32_t bx,
                            uint32_t by, uint32_t bz, char *err,
                            int32_t errlen) {
  if (!vk_enter()) {
    say(err, errlen, "no Vulkan device", VK_SUCCESS);
    return NULL;
  }
  if (nkinds < 0 || nkinds > 32) {
    say(err, errlen, "more than 32 bindings", VK_SUCCESS);
    return NULL;
  }
  vk_pipe *v = calloc(1, sizeof *v);
  if (!v) {
    say(err, errlen, "no memory", VK_SUCCESS);
    return NULL;
  }
  v->nkinds = nkinds;
  memcpy(v->kinds, kinds, (size_t)nkinds);
  rt_entersyscall(); // the driver compiles the module: milliseconds
  VkDescriptorSetLayoutBinding b[32];
  uint32_t nb = 0, nstorage = 0, nuniform = 0;
  for (int32_t i = 0; i < nkinds; i++) {
    if (!kinds[i])
      continue;
    b[nb++] = (VkDescriptorSetLayoutBinding){
        .binding = (uint32_t)i,
        .descriptorType = kinds[i] == 2 ? VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER
                                        : VK_DESCRIPTOR_TYPE_STORAGE_BUFFER,
        .descriptorCount = 1,
        .stageFlags = VK_SHADER_STAGE_COMPUTE_BIT};
    if (kinds[i] == 2)
      nuniform++;
    else
      nstorage++;
  }
  VkShaderModule mod = NULL;
  VkResult r;
  const char *what = "cannot create the descriptor set layout";
  VkDescriptorSetLayoutCreateInfo dli = {
      .sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO,
      .bindingCount = nb,
      .pBindings = b};
  if ((r = vkCreateDescriptorSetLayout(dev, &dli, NULL, &v->dsl)) != VK_SUCCESS)
    goto fail;
  what = "cannot create the pipeline layout";
  VkPipelineLayoutCreateInfo pli = {.sType = VK_STRUCTURE_TYPE_PIPELINE_LAYOUT_CREATE_INFO,
                                    .setLayoutCount = 1,
                                    .pSetLayouts = &v->dsl};
  if ((r = vkCreatePipelineLayout(dev, &pli, NULL, &v->layout)) != VK_SUCCESS)
    goto fail;
  // Some drivers (Mesa) do not check the module and crash on one that is
  // not SPIR-V: check the header here, so such code runs on the CPU.
  if (nbytes < 20 || nbytes % 4 != 0 || code[0] != 0x07230203u) {
    what = "the code is not a SPIR-V module";
    r = VK_SUCCESS;
    goto fail;
  }
  // The capabilities come first: a module with Int64 (11) needs
  // shaderInt64.
  for (uint32_t i = 5; i < nbytes / 4 && (code[i] & 0xffffu) == 17u && (code[i] >> 16) == 2u; i += 2)
    if (code[i + 1] == 11u && !(vk_flags & RT_VK_INT64)) {
      what = "the device has no 64-bit integers (shaderInt64)";
      r = VK_SUCCESS;
      goto fail;
    }
  what = "the driver rejects the SPIR-V module";
  VkShaderModuleCreateInfo smi = {.sType = VK_STRUCTURE_TYPE_SHADER_MODULE_CREATE_INFO,
                                  .codeSize = nbytes,
                                  .pCode = code};
  if ((r = vkCreateShaderModule(dev, &smi, NULL, &mod)) != VK_SUCCESS)
    goto fail;
  uint32_t size[3] = {bx, by, bz};
  VkSpecializationMapEntry me[3] = {{0, 0, 4}, {1, 4, 4}, {2, 8, 4}};
  VkSpecializationInfo spec = {.mapEntryCount = 3,
                               .pMapEntries = me,
                               .dataSize = sizeof size,
                               .pData = size};
  VkComputePipelineCreateInfo cpi = {
      .sType = VK_STRUCTURE_TYPE_COMPUTE_PIPELINE_CREATE_INFO,
      .stage = {.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO,
                .stage = VK_SHADER_STAGE_COMPUTE_BIT,
                .module = mod,
                .pName = "main",
                .pSpecializationInfo = &spec},
      .layout = v->layout};
  what = "the driver cannot compile the kernel";
  r = vkCreateComputePipelines(dev, NULL, 1, &cpi, NULL, &v->pipe);
  vkDestroyShaderModule(dev, mod, NULL);
  if (r != VK_SUCCESS)
    goto fail;
  VkDescriptorPoolSize sizes[2];
  uint32_t ns = 0;
  if (nstorage)
    sizes[ns++] = (VkDescriptorPoolSize){VK_DESCRIPTOR_TYPE_STORAGE_BUFFER, nstorage};
  if (nuniform)
    sizes[ns++] = (VkDescriptorPoolSize){VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER, nuniform};
  what = "cannot create the descriptor pool";
  VkDescriptorPoolCreateInfo dpi = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_POOL_CREATE_INFO,
                                    .maxSets = 1,
                                    .poolSizeCount = ns,
                                    .pPoolSizes = sizes};
  if (ns && (r = vkCreateDescriptorPool(dev, &dpi, NULL, &v->pool)) != VK_SUCCESS)
    goto fail;
  what = "cannot allocate the descriptor set";
  VkDescriptorSetAllocateInfo dsa = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_ALLOCATE_INFO,
                                     .descriptorPool = v->pool,
                                     .descriptorSetCount = 1,
                                     .pSetLayouts = &v->dsl};
  if (ns && (r = vkAllocateDescriptorSets(dev, &dsa, &v->set)) != VK_SUCCESS)
    goto fail;
  rt_exitsyscall();
  return v;
fail:
  rt_exitsyscall();
  say(err, errlen, what, r);
  rt_vk_release_pipeline(v);
  return NULL;
}

// memtype is the index of a host-visible, host-coherent memory type in
// bits, preferring device-local memory of a heap over 1 GiB (resizable
// BAR), or -1.
// memtype is the memory type for a buffer that the host maps: host-visible
// and coherent, cached when the device has such a type (CPU reads from
// uncached memory, such as a discrete GPU's memory through its PCIe window,
// take about 30 us per KB). It is -1 when bits allow none.
static int memtype(uint32_t bits) {
  const uint32_t hv = VK_MEMORY_PROPERTY_HOST_VISIBLE_BIT |
                      VK_MEMORY_PROPERTY_HOST_COHERENT_BIT;
  int any = -1;
  for (uint32_t i = 0; i < memprops.memoryTypeCount; i++) {
    const VkMemoryType *t = &memprops.memoryTypes[i];
    if (!(bits & (1u << i)) || (t->propertyFlags & hv) != hv)
      continue;
    if (t->propertyFlags & VK_MEMORY_PROPERTY_HOST_CACHED_BIT)
      return (int)i;
    if (any < 0)
      any = (int)i;
  }
  return any;
}

// devtype is the device-local memory type for the kernel's copy of a
// buffer, or -1 when bits allow none.
static int devtype(uint32_t bits) {
  for (uint32_t i = 0; i < memprops.memoryTypeCount; i++)
    if ((bits & (1u << i)) &&
        (memprops.memoryTypes[i].propertyFlags & VK_MEMORY_PROPERTY_DEVICE_LOCAL_BIT))
      return (int)i;
  return -1;
}

static void vk_destroy_buffer(vk_buf *b) {
  if (b->dbuf)
    vkDestroyBuffer(dev, b->dbuf, NULL);
  if (b->dmem)
    vkFreeMemory(dev, b->dmem, NULL);
  if (b->buf)
    vkDestroyBuffer(dev, b->buf, NULL);
  if (b->mem)
    vkFreeMemory(dev, b->mem, NULL); // unmaps
  free(b);
}

// Released buffers wait here for a request of the same size. A launch
// takes a buffer for each binding and releases them after it; creating a
// buffer costs about 180 us on NVIDIA (vkAllocateMemory), ten times the
// launch. At most VK_CACHE_N buffers and VK_CACHE_BYTES bytes wait; a
// release over the limit destroys the buffer. Callers serialize the buffer
// calls with rt_vk_launch.
enum { VK_CACHE_N = 64, VK_CACHE_BYTES = 16 << 20 };
static vk_buf *vk_cache[VK_CACHE_N];
static int vk_ncache;
static VkDeviceSize vk_cache_bytes;

RT_API void rt_vk_release_buffer(void *p) {
  vk_buf *b = p;
  if (!b)
    return;
  if (b->map && vk_ncache < VK_CACHE_N && vk_cache_bytes + b->size <= VK_CACHE_BYTES) {
    vk_cache[vk_ncache++] = b;
    vk_cache_bytes += b->size;
    return;
  }
  vk_destroy_buffer(b);
}

// rt_vk_buffer returns a zeroed buffer of at least bytes bytes (4 at
// least: a bounds check reads element 0 of an empty slice), or NULL.
RT_API void *rt_vk_buffer(uintptr_t bytes) {
  if (!vk_enter())
    return NULL;
  if (bytes < 4)
    bytes = 4;
  bytes = (bytes + 15) & ~(uintptr_t)15;
  for (int i = vk_ncache - 1; i >= 0; i--) {
    vk_buf *c = vk_cache[i];
    if (c->size != bytes)
      continue;
    vk_cache[i] = vk_cache[--vk_ncache];
    vk_cache_bytes -= c->size;
    memset(c->map, 0, bytes);
    return c;
  }
  vk_buf *b = calloc(1, sizeof *b);
  if (!b)
    return NULL;
  b->size = bytes;
  const VkFlags use = VK_BUFFER_USAGE_STORAGE_BUFFER_BIT |
                      VK_BUFFER_USAGE_UNIFORM_BUFFER_BIT |
                      VK_BUFFER_USAGE_TRANSFER_SRC_BIT |
                      VK_BUFFER_USAGE_TRANSFER_DST_BIT;
  VkBufferCreateInfo bci = {.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO,
                            .size = bytes,
                            .usage = use,
                            .sharingMode = VK_SHARING_MODE_EXCLUSIVE};
  if (vkCreateBuffer(dev, &bci, NULL, &b->buf) != VK_SUCCESS)
    goto fail;
  VkMemoryRequirements req;
  vkGetBufferMemoryRequirements(dev, b->buf, &req);
  int t = memtype(req.memoryTypeBits);
  if (t < 0)
    goto fail;
  VkMemoryAllocateInfo mai = {.sType = VK_STRUCTURE_TYPE_MEMORY_ALLOCATE_INFO,
                              .allocationSize = req.size,
                              .memoryTypeIndex = (uint32_t)t};
  if (vkAllocateMemory(dev, &mai, NULL, &b->mem) != VK_SUCCESS ||
      vkBindBufferMemory(dev, b->buf, b->mem, 0) != VK_SUCCESS ||
      vkMapMemory(dev, b->mem, 0, req.size, 0, &b->map) != VK_SUCCESS)
    goto fail;
  memset(b->map, 0, bytes);
  if (memprops.memoryTypes[t].propertyFlags & VK_MEMORY_PROPERTY_DEVICE_LOCAL_BIT)
    return b; // the kernel uses this memory directly
  if (vkCreateBuffer(dev, &bci, NULL, &b->dbuf) != VK_SUCCESS)
    goto fail;
  vkGetBufferMemoryRequirements(dev, b->dbuf, &req);
  int d = devtype(req.memoryTypeBits);
  if (d < 0) { // no device memory for it: the kernel uses the host memory
    vkDestroyBuffer(dev, b->dbuf, NULL);
    b->dbuf = 0;
    return b;
  }
  mai.allocationSize = req.size;
  mai.memoryTypeIndex = (uint32_t)d;
  if (vkAllocateMemory(dev, &mai, NULL, &b->dmem) != VK_SUCCESS ||
      vkBindBufferMemory(dev, b->dbuf, b->dmem, 0) != VK_SUCCESS)
    goto fail;
  return b;
fail:
  vk_destroy_buffer(b);
  return NULL;
}

RT_API void *rt_vk_contents(void *p) { return p ? ((vk_buf *)p)->map : NULL; }

// rt_vk_launch runs the pipeline p on a grid of gx*gy*gz blocks, with
// bufs[i] at binding i (NULL: none), and waits for it. It returns 0, or -1
// with the reason in err. Callers serialize it.
RT_API int32_t rt_vk_launch(void *p, uint32_t gx, uint32_t gy, uint32_t gz,
                            void *const *bufs, int32_t nbufs, char *err,
                            int32_t errlen) {
  vk_pipe *v = p;
  if (!v || !vk_enter()) {
    say(err, errlen, "no Vulkan device", VK_SUCCESS);
    return -1;
  }
  VkDescriptorBufferInfo bi[32];
  VkWriteDescriptorSet w[32];
  uint32_t nw = 0;
  for (int32_t i = 0; i < v->nkinds && i < nbufs; i++) {
    if (!v->kinds[i])
      continue;
    const vk_buf *b = bufs[i];
    if (!b) {
      say(err, errlen, "a binding has no buffer", VK_SUCCESS);
      return -1;
    }
    bi[nw] = (VkDescriptorBufferInfo){b->dbuf ? b->dbuf : b->buf, 0, b->size};
    w[nw] = (VkWriteDescriptorSet){
        .sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET,
        .dstSet = v->set,
        .dstBinding = (uint32_t)i,
        .descriptorCount = 1,
        .descriptorType = v->kinds[i] == 2 ? VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER
                                           : VK_DESCRIPTOR_TYPE_STORAGE_BUFFER,
        .pBufferInfo = &bi[nw]};
    nw++;
  }
  if (nw)
    vkUpdateDescriptorSets(dev, nw, w, 0, NULL);
  VkResult r;
  const char *what = "cannot record the command buffer";
  VkCommandBufferBeginInfo cbi = {.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO,
                                  .flags = VK_COMMAND_BUFFER_USAGE_ONE_TIME_SUBMIT_BIT};
  if ((r = vkResetCommandBuffer(cmd, 0)) != VK_SUCCESS ||
      (r = vkBeginCommandBuffer(cmd, &cbi)) != VK_SUCCESS)
    goto fail;
  // Host writes before the submit are visible to it (the submit is a host
  // memory dependency). The shader's writes become visible to the host
  // through the barriers and the fence. A buffer with a device copy goes
  // to it before the kernel and comes back after it.
  int copies = 0;
  for (int32_t i = 0; i < v->nkinds && i < nbufs; i++) {
    const vk_buf *b = bufs[i];
    if (v->kinds[i] && b->dbuf) {
      VkBufferCopy c = {0, 0, b->size};
      vkCmdCopyBuffer(cmd, b->buf, b->dbuf, 1, &c);
      copies++;
    }
  }
  if (copies) {
    VkMemoryBarrier in = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
                          .srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT,
                          .dstAccessMask = VK_ACCESS_SHADER_READ_BIT |
                                           VK_ACCESS_SHADER_WRITE_BIT |
                                           VK_ACCESS_UNIFORM_READ_BIT};
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT,
                         VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT, 0, 1, &in, 0,
                         NULL, 0, NULL);
  }
  vkCmdBindPipeline(cmd, VK_PIPELINE_BIND_POINT_COMPUTE, v->pipe);
  if (v->set)
    vkCmdBindDescriptorSets(cmd, VK_PIPELINE_BIND_POINT_COMPUTE, v->layout, 0,
                            1, &v->set, 0, NULL);
  vkCmdDispatch(cmd, gx, gy, gz);
  VkMemoryBarrier mb = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
                        .srcAccessMask = VK_ACCESS_SHADER_WRITE_BIT,
                        .dstAccessMask = VK_ACCESS_HOST_READ_BIT |
                                         VK_ACCESS_TRANSFER_READ_BIT};
  vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT,
                       VK_PIPELINE_STAGE_HOST_BIT | VK_PIPELINE_STAGE_TRANSFER_BIT,
                       0, 1, &mb, 0, NULL, 0, NULL);
  if (copies) {
    for (int32_t i = 0; i < v->nkinds && i < nbufs; i++) {
      const vk_buf *b = bufs[i];
      if (v->kinds[i] && b->dbuf) {
        VkBufferCopy c = {0, 0, b->size};
        vkCmdCopyBuffer(cmd, b->dbuf, b->buf, 1, &c);
      }
    }
    VkMemoryBarrier out = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
                           .srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT,
                           .dstAccessMask = VK_ACCESS_HOST_READ_BIT};
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT,
                         VK_PIPELINE_STAGE_HOST_BIT, 0, 1, &out, 0, NULL, 0, NULL);
  }
  if ((r = vkEndCommandBuffer(cmd)) != VK_SUCCESS)
    goto fail;
  what = "cannot submit the kernel";
  VkSubmitInfo si = {.sType = VK_STRUCTURE_TYPE_SUBMIT_INFO,
                     .commandBufferCount = 1,
                     .pCommandBuffers = &cmd};
  if ((r = vkResetFences(dev, 1, &fence)) != VK_SUCCESS ||
      (r = vkQueueSubmit(queue, 1, &si, fence)) != VK_SUCCESS)
    goto fail;
  what = "the kernel failed";
  rt_entersyscall();
  r = vkWaitForFences(dev, 1, &fence, 1, UINT64_MAX);
  rt_exitsyscall();
  if (r != VK_SUCCESS)
    goto fail;
  return 0;
fail:
  say(err, errlen, what, r);
  return -1;
}

#else

typedef int rt_vk_unused; // the Vulkan device is for 64-bit Linux

#endif
